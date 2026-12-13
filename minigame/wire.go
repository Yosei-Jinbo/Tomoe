package minigame

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// ---------- 発展B：通信の形式 ----------
//
// どのマシンでも同じバイト列になるよう、Hash と同じく並べ方を固定します。
// 数はすべてリトルエンディアン、int は幅を決めて書きます。
//
// 共通の先頭：version u8 ‖ type u8
//
//	type 1 Hello     c→s  player u16
//	type 2 Inputs    c→s  player u16 ‖ count u8 ‖ count 個の (seq u32 ‖ dx i8)
//	type 3 Snapshot  s→c  tick u64 ‖ n u16 ‖ n 個の pos i64 ‖ n 個の lastSeq u32
//	type 4 Ping      c→s  nonce u64
//	type 5 Pong      s→c  nonce u64（Ping のものをそのまま返す）
//
// 発展C：サーバと検証役のあいだ（TCP。各メッセージの前に長さ u32 をつける。ReadFrame）
//
//	type 6 Segment   s→v  from u64 ‖ to u64 ‖ startHash 32 ‖ endHash 32 ‖ count u32
//	                      ‖ count 個の (tick u64 ‖ player u16 ‖ seq u32 ‖ dx i8)
//	type 7 Query     v→s  tick u64                       「H[tick] を教えて」
//	type 8 Answer    s→v  tick u64 ‖ known u8 ‖ hash 32  known=0 ならまだその tick がない
//
// 受け取ったバイト列は信用しません。Decode は長さ・種類・上限を確かめ、
// 合わなければ ErrMalformed を返します。どんなバイト列を渡しても panic しません。

const (
	WireVersion = 1
	// MaxPlayers は1つの Snapshot に入るプレイヤーの上限です。
	// 100 人で Snapshot は 1212 バイトになり、1パケット（約 1472 バイト）に収まります。
	MaxPlayers = 100
	// MaxBatch は1つの Inputs に詰められる入力の上限です。
	MaxBatch = 32
	// MaxSegmentTicks は1つの区間の長さの上限です。とても長い区間を送りつけて
	// 検証役にリプレイさせ続ける、という嫌がらせを防ぎます。
	MaxSegmentTicks = 100_000
	// MaxFrame は TCP で受け取る1メッセージの大きさの上限です。
	MaxFrame = 4 << 20
)

type MsgType uint8

const (
	MsgHello    MsgType = 1
	MsgInputs   MsgType = 2
	MsgSnapshot MsgType = 3
	MsgPing     MsgType = 4
	MsgPong     MsgType = 5
	MsgSegment  MsgType = 6
	MsgQuery    MsgType = 7
	MsgAnswer   MsgType = 8
)

var ErrMalformed = errors.New("wire: malformed message")

var le = binary.LittleEndian

func header(t MsgType, bodySize int) []byte {
	buf := make([]byte, 2, 2+bodySize)
	buf[0] = WireVersion
	buf[1] = byte(t)
	return buf
}

// PeekType は先頭の2バイトを確かめ、メッセージの種類を返します。
func PeekType(b []byte) (MsgType, error) {
	if len(b) < 2 || b[0] != WireVersion {
		return 0, ErrMalformed
	}
	t := MsgType(b[1])
	if t < MsgHello || t > MsgAnswer {
		return 0, ErrMalformed
	}
	return t, nil
}

// body は種類が want であることを確かめ、先頭の2バイトを除いた本体を返します。
func body(b []byte, want MsgType) ([]byte, error) {
	t, err := PeekType(b)
	if err != nil {
		return nil, err
	}
	if t != want {
		return nil, fmt.Errorf("%w: type %d, want %d", ErrMalformed, t, want)
	}
	return b[2:], nil
}

// Encode に範囲外の値を渡すのは呼び出し側の誤りなので、panic します。
func checkPlayer(p int) {
	if p < 0 || p >= MaxPlayers {
		panic(fmt.Sprintf("wire: player %d is out of range", p))
	}
}

// ----- Hello -----

func EncodeHello(player int) []byte {
	checkPlayer(player)
	return le.AppendUint16(header(MsgHello, 2), uint16(player))
}

func DecodeHello(b []byte) (player int, err error) {
	p, err := body(b, MsgHello)
	if err != nil {
		return 0, err
	}
	if len(p) != 2 {
		return 0, ErrMalformed
	}
	player = int(le.Uint16(p))
	if player >= MaxPlayers {
		return 0, ErrMalformed
	}
	return player, nil
}

// ----- Inputs -----

// EncodeInputs は1人ぶんの入力を1つのパケットにまとめます。
// ins はすべて同じ player のもので、Seq の昇順に並んでいる必要があります。
func EncodeInputs(player int, ins []Input) []byte {
	checkPlayer(player)
	if len(ins) == 0 || len(ins) > MaxBatch {
		panic(fmt.Sprintf("wire: %d inputs in one packet", len(ins)))
	}
	buf := header(MsgInputs, 3+5*len(ins))
	buf = le.AppendUint16(buf, uint16(player))
	buf = append(buf, byte(len(ins)))
	for _, in := range ins {
		if in.Player != player {
			panic("wire: inputs of different players in one packet")
		}
		if in.DX < math.MinInt8 || in.DX > math.MaxInt8 {
			panic(fmt.Sprintf("wire: DX %d does not fit in int8", in.DX))
		}
		buf = le.AppendUint32(buf, in.Seq)
		buf = append(buf, byte(int8(in.DX)))
	}
	return buf
}

// DecodeInputs は Inputs を読みます。Seq が 0 のもの、昇順でないものは不正とします。
func DecodeInputs(b []byte) ([]Input, error) {
	p, err := body(b, MsgInputs)
	if err != nil {
		return nil, err
	}
	if len(p) < 3 {
		return nil, ErrMalformed
	}
	player := int(le.Uint16(p))
	n := int(p[2])
	if player >= MaxPlayers || n == 0 || n > MaxBatch || len(p) != 3+5*n {
		return nil, ErrMalformed
	}
	ins := make([]Input, n)
	var prev uint32
	for i := range ins {
		r := p[3+5*i:]
		seq := le.Uint32(r)
		if seq <= prev { // 0 も、ここで弾かれる
			return nil, ErrMalformed
		}
		prev = seq
		ins[i] = Input{Player: player, Seq: seq, DX: int(int8(r[4]))}
	}
	return ins, nil
}

// ----- Snapshot -----

func EncodeSnapshot(s Snapshot) []byte {
	n := len(s.Pos)
	if n > MaxPlayers || len(s.LastSeq) != n {
		panic(fmt.Sprintf("wire: snapshot with %d positions and %d seqs", n, len(s.LastSeq)))
	}
	buf := header(MsgSnapshot, 10+12*n)
	buf = le.AppendUint64(buf, s.Tick)
	buf = le.AppendUint16(buf, uint16(n))
	for _, pos := range s.Pos {
		buf = le.AppendUint64(buf, uint64(int64(pos)))
	}
	for _, seq := range s.LastSeq {
		buf = le.AppendUint32(buf, seq)
	}
	return buf
}

func DecodeSnapshot(b []byte) (Snapshot, error) {
	p, err := body(b, MsgSnapshot)
	if err != nil {
		return Snapshot{}, err
	}
	if len(p) < 10 {
		return Snapshot{}, ErrMalformed
	}
	n := int(le.Uint16(p[8:]))
	if n > MaxPlayers || len(p) != 10+12*n {
		return Snapshot{}, ErrMalformed
	}
	s := Snapshot{Tick: le.Uint64(p), Pos: make([]int, n), LastSeq: make([]uint32, n)}
	r := p[10:]
	for i := range n {
		s.Pos[i] = int(int64(le.Uint64(r[8*i:])))
	}
	r = r[8*n:]
	for i := range n {
		s.LastSeq[i] = le.Uint32(r[4*i:])
	}
	return s, nil
}

// ----- Ping / Pong -----

func EncodePing(nonce uint64) []byte { return le.AppendUint64(header(MsgPing, 8), nonce) }
func EncodePong(nonce uint64) []byte { return le.AppendUint64(header(MsgPong, 8), nonce) }

func DecodePing(b []byte) (uint64, error) { return decodeNonce(b, MsgPing) }
func DecodePong(b []byte) (uint64, error) { return decodeNonce(b, MsgPong) }

func decodeNonce(b []byte, t MsgType) (uint64, error) {
	p, err := body(b, t)
	if err != nil {
		return 0, err
	}
	if len(p) != 8 {
		return 0, ErrMalformed
	}
	return le.Uint64(p), nil
}

// ---------- 入力の記録のファイル形式（発展C で検証役へ送るときにも使う） ----------
//
//	"MGL1" ‖ players u16 ‖ ticks u64 ‖ count u32
//	‖ count 個の (tick u64 ‖ player u16 ‖ seq u32 ‖ dx i8)

var logMagic = [4]byte{'M', 'G', 'L', '1'}

const (
	logHeaderSize = 4 + 2 + 8 + 4
	logEntrySize  = 8 + 2 + 4 + 1
)

// appendLogEntries は記録の各要素を (tick u64 ‖ player u16 ‖ seq u32 ‖ dx i8) で並べます。
func appendLogEntries(buf []byte, log []LoggedInput) []byte {
	for _, e := range log {
		checkPlayer(e.In.Player)
		if e.In.DX < math.MinInt8 || e.In.DX > math.MaxInt8 {
			panic(fmt.Sprintf("wire: DX %d does not fit in int8", e.In.DX))
		}
		buf = le.AppendUint64(buf, e.Tick)
		buf = le.AppendUint16(buf, uint16(e.In.Player))
		buf = le.AppendUint32(buf, e.In.Seq)
		buf = append(buf, byte(int8(e.In.DX)))
	}
	return buf
}

// readLogEntries は appendLogEntries の逆です。b の長さは count*logEntrySize であること。
func readLogEntries(b []byte, count int) []LoggedInput {
	log := make([]LoggedInput, count)
	for i := range log {
		e := b[logEntrySize*i:]
		log[i] = LoggedInput{
			Tick: le.Uint64(e),
			In:   Input{Player: int(le.Uint16(e[8:])), Seq: le.Uint32(e[10:]), DX: int(int8(e[14]))},
		}
	}
	return log
}

func EncodeLog(players int, ticks uint64, log []LoggedInput) []byte {
	buf := make([]byte, 0, logHeaderSize+logEntrySize*len(log))
	buf = append(buf, logMagic[:]...)
	buf = le.AppendUint16(buf, uint16(players))
	buf = le.AppendUint64(buf, ticks)
	buf = le.AppendUint32(buf, uint32(len(log)))
	return appendLogEntries(buf, log)
}

// DecodeLog は記録を読みます。Replay の前提（Tick の昇順、Tick < ticks、
// player < players）を満たさない記録は不正とします。
func DecodeLog(b []byte) (players int, ticks uint64, log []LoggedInput, err error) {
	if len(b) < logHeaderSize || [4]byte(b[:4]) != logMagic {
		return 0, 0, nil, ErrMalformed
	}
	players = int(le.Uint16(b[4:]))
	ticks = le.Uint64(b[6:])
	count := uint64(le.Uint32(b[14:]))
	if players == 0 || players > MaxPlayers ||
		uint64(len(b)) != logHeaderSize+logEntrySize*count {
		return 0, 0, nil, ErrMalformed
	}
	log = readLogEntries(b[logHeaderSize:], int(count))
	if err := checkLog(log, players, 0, ticks); err != nil {
		return 0, 0, nil, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	return players, ticks, log, nil
}

// ---------- 発展C：区間・問い合わせ・答え ----------

const segmentHeaderSize = 8 + 8 + 32 + 32 + 4

func EncodeSegment(seg Segment) []byte {
	buf := header(MsgSegment, segmentHeaderSize+logEntrySize*len(seg.Log))
	buf = le.AppendUint64(buf, seg.From)
	buf = le.AppendUint64(buf, seg.To)
	buf = append(buf, seg.StartHash[:]...)
	buf = append(buf, seg.EndHash[:]...)
	buf = le.AppendUint32(buf, uint32(len(seg.Log)))
	return appendLogEntries(buf, seg.Log)
}

// DecodeSegment は区間を読みます。長さが 1〜MaxSegmentTicks でない区間、
// 区間の外や昇順でない入力を含む区間は不正とします。プレイヤー数はここでは分からないので、
// player が範囲内かは Verifier.Check が確かめます。
func DecodeSegment(b []byte) (Segment, error) {
	p, err := body(b, MsgSegment)
	if err != nil {
		return Segment{}, err
	}
	if len(p) < segmentHeaderSize {
		return Segment{}, ErrMalformed
	}
	seg := Segment{From: le.Uint64(p), To: le.Uint64(p[8:])}
	copy(seg.StartHash[:], p[16:48])
	copy(seg.EndHash[:], p[48:80])
	count := uint64(le.Uint32(p[80:]))
	if seg.To <= seg.From || seg.To-seg.From > MaxSegmentTicks ||
		uint64(len(p)) != segmentHeaderSize+logEntrySize*count {
		return Segment{}, ErrMalformed
	}
	seg.Log = readLogEntries(p[segmentHeaderSize:], int(count))
	if err := checkLog(seg.Log, MaxPlayers, seg.From, seg.To); err != nil {
		return Segment{}, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	return seg, nil
}

func EncodeQuery(tick uint64) []byte { return le.AppendUint64(header(MsgQuery, 8), tick) }

func DecodeQuery(b []byte) (uint64, error) {
	p, err := body(b, MsgQuery)
	if err != nil {
		return 0, err
	}
	if len(p) != 8 {
		return 0, ErrMalformed
	}
	return le.Uint64(p), nil
}

func EncodeAnswer(tick uint64, hash [32]byte, known bool) []byte {
	buf := le.AppendUint64(header(MsgAnswer, 41), tick)
	if known {
		buf = append(buf, 1)
	} else {
		buf = append(buf, 0)
	}
	return append(buf, hash[:]...)
}

func DecodeAnswer(b []byte) (tick uint64, hash [32]byte, known bool, err error) {
	p, err := body(b, MsgAnswer)
	if err != nil {
		return 0, hash, false, err
	}
	if len(p) != 41 || p[8] > 1 {
		return 0, hash, false, ErrMalformed
	}
	copy(hash[:], p[9:])
	return le.Uint64(p), hash, p[8] == 1, nil
}

// ----- TCP の上の枠 -----

// WriteFrame は、長さ u32 ‖ メッセージ を書きます。
func WriteFrame(w io.Writer, msg []byte) error {
	if len(msg) > MaxFrame {
		return fmt.Errorf("wire: frame of %d bytes exceeds MaxFrame", len(msg))
	}
	buf := le.AppendUint32(make([]byte, 0, 4+len(msg)), uint32(len(msg)))
	_, err := w.Write(append(buf, msg...))
	return err
}

// ReadFrame は WriteFrame で書かれた1メッセージを読みます。
// 長さが MaxFrame を超えるものは、読む前に ErrMalformed にします（巨大な確保を防ぐ）。
func ReadFrame(r io.Reader) ([]byte, error) {
	var n [4]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return nil, err
	}
	size := le.Uint32(n[:])
	if size < 2 || size > MaxFrame {
		return nil, ErrMalformed
	}
	msg := make([]byte, size)
	if _, err := io.ReadFull(r, msg); err != nil {
		return nil, err
	}
	return msg, nil
}

// ---------- 発展D：チェックポイントのファイル形式 ----------
//
//	"MGC1" ‖ tick u64 ‖ n u16 ‖ n 個の pos i64 ‖ n 個の lastSeq u32 ‖ chain 32 ‖ prev 32

var checkpointMagic = [4]byte{'M', 'G', 'C', '1'}

func EncodeCheckpoint(cp Checkpoint) []byte {
	n := len(cp.State.Pos)
	if n == 0 || n > MaxPlayers || len(cp.LastSeq) != n {
		panic(fmt.Sprintf("wire: checkpoint with %d positions and %d seqs", n, len(cp.LastSeq)))
	}
	buf := make([]byte, 0, 4+10+12*n+64)
	buf = append(buf, checkpointMagic[:]...)
	buf = le.AppendUint64(buf, cp.State.Tick)
	buf = le.AppendUint16(buf, uint16(n))
	for _, pos := range cp.State.Pos {
		buf = le.AppendUint64(buf, uint64(int64(pos)))
	}
	for _, seq := range cp.LastSeq {
		buf = le.AppendUint32(buf, seq)
	}
	buf = append(buf, cp.Chain[:]...)
	return append(buf, cp.Prev[:]...)
}

// DecodeCheckpoint はチェックポイントを読みます。形だけを確かめ、中身の整合は Consistent で確かめます。
func DecodeCheckpoint(b []byte) (Checkpoint, error) {
	if len(b) < 14 || [4]byte(b[:4]) != checkpointMagic {
		return Checkpoint{}, ErrMalformed
	}
	n := int(le.Uint16(b[12:]))
	if n == 0 || n > MaxPlayers || len(b) != 14+12*n+64 {
		return Checkpoint{}, ErrMalformed
	}
	cp := Checkpoint{State: State{Tick: le.Uint64(b[4:]), Pos: make([]int, n)}, LastSeq: make([]uint32, n)}
	r := b[14:]
	for i := range n {
		cp.State.Pos[i] = int(int64(le.Uint64(r[8*i:])))
	}
	r = r[8*n:]
	for i := range n {
		cp.LastSeq[i] = le.Uint32(r[4*i:])
	}
	r = r[4*n:]
	copy(cp.Chain[:], r[:32])
	copy(cp.Prev[:], r[32:64])
	return cp, nil
}
