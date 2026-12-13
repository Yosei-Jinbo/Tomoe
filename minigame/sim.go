// Package minigame は、ネットワーク越しのゲームの最小モデルです。
// 実際の通信は使わず、遅延つきのキューで「回線」を模擬します。
package minigame

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// ---------- データ型 ----------

// Input はプレイヤーの1回の操作です。
type Input struct {
	Player int    // 誰の操作か
	Seq    uint32 // クライアントが振る通し番号（1 から）
	DX     int    // 動かしたい量。正しい値は -1, 0, +1 のどれか
}

// LoggedInput は「どの tick で適用されたか」つきの入力です。
type LoggedInput struct {
	Tick uint64
	In   Input
}

// State はゲームの状態のすべてです。
type State struct {
	Tick uint64 // 何 tick 進んだか
	Pos  []int  // Pos[p] はプレイヤー p の位置（1次元）
}

// Snapshot はサーバがクライアントに配る状態の写しです。
type Snapshot struct {
	Tick    uint64
	Pos     []int
	LastSeq []uint32 // LastSeq[p] はプレイヤー p の入力のうち、処理済みの最後の番号
}

// ---------- 課題1：ルール ----------

// Apply は位置に入力を1つ適用して、新しい位置を返します。
// サーバも、クライアントの予測も、必ずこの関数を使います。
// DX が -1〜+1 の範囲を超えていたら、範囲内に丸めます（不正な入力への備え）。
func Apply(pos int, in Input) int {
	dx := in.DX
	if dx > 1 {
		dx = 1
	} else if dx < -1 {
		dx = -1
	}
	return pos + dx
}

// ---------- 課題2：サーバ ----------

type Server struct {
	State   State
	LastSeq []uint32
	Log     []LoggedInput // 適用した入力の記録
	inbox   []Input       // 届いたがまだ適用していない入力

	// DropStale が true なら、Seq が LastSeq 以下の入力（重複した入力と、
	// あとの番号に追い越された古い入力）を適用せずに捨てます（発展B-2）。
	// 捨てた入力は Log に入らないので、Replay はこの設定に関係なく同じ結果になります。
	DropStale bool
}

func NewServer(players int) *Server {
	return &Server{
		State:   State{Pos: make([]int, players)},
		LastSeq: make([]uint32, players),
	}
}

// NewServerFrom は、別のサーバから引き継いだ状態と LastSeq で始まるサーバを作ります（発展D）。
// どちらもコピーするので、渡したスライスとは共有しません。Log は空から始まります。
func NewServerFrom(st State, lastSeq []uint32) *Server {
	if len(lastSeq) != len(st.Pos) {
		panic("NewServerFrom: len(lastSeq) != len(st.Pos)")
	}
	return &Server{
		State:   State{Tick: st.Tick, Pos: append([]int(nil), st.Pos...)},
		LastSeq: append([]uint32(nil), lastSeq...),
	}
}

// Receive は届いた入力を受け取ります（まだ適用しません）。
func (s *Server) Receive(in Input) { s.inbox = append(s.inbox, in) }

// Step は 1 tick 進めます。
//  1. inbox の入力を届いた順に適用する（Pos と LastSeq を更新し、Log に追記する。
//     Log の Tick には「適用した時点の State.Tick」を入れる）
//  2. inbox を空にする
//  3. State.Tick を 1 増やす
//  4. 状態の写し（Snapshot）を返す。スライスは必ずコピーすること
func (s *Server) Step() Snapshot {
	// 1. 届いた入力を、届いた順にすべて適用する
	for _, in := range s.inbox {
		p := in.Player
		if p < 0 || p >= len(s.State.Pos) {
			continue // 存在しないプレイヤーの入力は捨てる（通信から来た値は信用しない）
		}
		if s.DropStale && in.Seq <= s.LastSeq[p] {
			continue // 重複した入力か、追い越された古い入力
		}
		s.State.Pos[p] = Apply(s.State.Pos[p], in)
		s.LastSeq[p] = in.Seq
		s.Log = append(s.Log, LoggedInput{Tick: s.State.Tick, In: in})
	}
	// 2. inbox を空にする
	s.inbox = nil
	// 3. tick を進める
	s.State.Tick++
	// 4. 写しを返す（スライスはコピーして、サーバの中身と共有しない）
	return Snapshot{
		Tick:    s.State.Tick,
		Pos:     append([]int(nil), s.State.Pos...),
		LastSeq: append([]uint32(nil), s.LastSeq...),
	}
}

// ---------- 課題2〜4：クライアント ----------

type Client struct {
	ID        int
	Predict   bool // true なら、サーバの返事を待たずに自分の画面を先に動かす
	Reconcile bool // true なら、サーバの返事が来たとき未処理の入力をやり直す
	Pos       int  // 画面に表示している自分の位置
	nextSeq   uint32
	pending   []Input // 送ったが、まだサーバに処理されていない入力

	// DropStale が true なら、すでに反映したものより古い Snapshot を無視します（発展B-2）。
	DropStale bool
	lastTick  uint64 // 反映した Snapshot のうち、最も新しい Tick

	// KeepAcked は、処理済みと返ってきた入力を、新しいほうから何個まで覚えておくかです（発展D）。
	// サーバが交代して巻き戻ったとき、新しいサーバが知らない入力を送り直すのに使います。
	// 0 なら覚えません（巻き戻った入力は失われ、画面が戻る）。Reconcile のときだけ使います。
	KeepAcked int
	acked     []Input // 処理済みと返ってきた入力（新しいほうから最大 KeepAcked 個）
	rejoin    bool    // ResetServer のあと、まだ新しいサーバの Snapshot を反映していない
}

// MakeInput は操作から Input を作ります。
//   - （課題2）通し番号を 1 から順に振って Input を作り、返す
//   - （課題3）Predict なら、自分の Pos にすぐ適用する
//   - （課題4）Reconcile なら、pending に覚えておく
func (c *Client) MakeInput(dx int) Input {
	c.nextSeq++ // 先に増やすので、最初の番号は 1
	in := Input{Player: c.ID, Seq: c.nextSeq, DX: dx}
	if c.Predict {
		c.Pos = Apply(c.Pos, in) // サーバと同じルールで先に動かす
	}
	if c.Reconcile {
		c.pending = append(c.pending, in)
	}
	return in
}

// OnSnapshot はサーバから届いた状態を反映します。
//   - （課題2）Pos をサーバの値で上書きする（サーバが正しい）
//   - （課題4）Reconcile なら、pending から処理済みの入力（Seq <= LastSeq）を捨て、
//     残りを Pos に適用し直す
//   - （発展B-2）DropStale なら、古い Snapshot は反映しない
//   - （発展D）ResetServer のあとの最初の Snapshot では、覚えておいた処理済みの入力のうち
//     新しいサーバが知らないもの（Seq > LastSeq）を pending に戻す
//
// 反映したら true、古いので無視したら false を返します。
func (c *Client) OnSnapshot(s Snapshot) bool {
	if c.DropStale && s.Tick <= c.lastTick {
		return false
	}
	c.lastTick = max(c.lastTick, s.Tick)
	c.Pos = s.Pos[c.ID] // サーバの値が正しい
	if !c.Reconcile {
		return true
	}
	last := s.LastSeq[c.ID]
	if c.rejoin {
		// 新しいサーバが知らない入力を、覚えておいた処理済みの入力から pending の前に戻す
		c.rejoin = false
		var back, keep []Input
		for _, in := range c.acked {
			if in.Seq > last {
				back = append(back, in)
			} else {
				keep = append(keep, in)
			}
		}
		c.pending = append(back, c.pending...)
		c.acked = keep
	}
	// サーバが処理済みの入力を捨てる（KeepAcked なら覚えておく）
	rest := c.pending[:0]
	for _, in := range c.pending {
		if in.Seq > last {
			rest = append(rest, in)
		} else if c.KeepAcked > 0 {
			c.acked = append(c.acked, in)
		}
	}
	c.pending = rest
	if len(c.acked) > c.KeepAcked {
		c.acked = append([]Input(nil), c.acked[len(c.acked)-c.KeepAcked:]...)
	}
	// まだ処理されていない入力を、サーバの値の上に重ね直す
	for _, in := range c.pending {
		c.Pos = Apply(c.Pos, in)
	}
	return true
}

// Pending は、送ったがまだサーバに処理されていない入力の数です。
// Reconcile のときだけ数えます（それ以外は常に 0）。
func (c *Client) Pending() int { return len(c.pending) }

// Unacked は、まだサーバに処理されていない入力のうち、古いほうから最大 n 個を返します
// （発展B-2 の再送に使う）。Reconcile のときだけ中身があります。
//
// 古いほうから送るのは、DropStale のサーバが Seq の順にしか受け入れないためです。
// 新しいほうだけを送ると、それより古い入力は LastSeq に追い越されて二度と適用されません。
// 未処理の入力が n 個を超えるほどたまったとき（サーバの交代のあとなど）は、
// 1回に n 個ずつ、古い順に取り戻していきます。
func (c *Client) Unacked(n int) []Input {
	p := c.pending
	if len(p) > n {
		p = p[:n]
	}
	return append([]Input(nil), p...)
}

// ResetServer は、つなぐサーバを替えたときに呼びます（発展D）。
// 新しいサーバの Tick は前のサーバより小さいことがある（確かめ済みの状態まで巻き戻る）ので、
// 覚えている最新の Tick を忘れます。次に反映する Snapshot で、巻き戻った入力を pending に戻します。
func (c *Client) ResetServer() {
	c.lastTick = 0
	c.rejoin = true
}

// ---------- 課題5：状態のハッシュとリプレイ ----------

// Hash は状態から SHA-256 を計算します。
// 同じ状態なら、どのマシンでも同じ値になる必要があります。
// 並べ方：Tick（8バイト、リトルエンディアン）、続けて各 Pos（int64 として8バイトずつ）。
func (s State) Hash() [32]byte {
	buf := make([]byte, 0, 8+8*len(s.Pos))
	buf = binary.LittleEndian.AppendUint64(buf, s.Tick)
	for _, p := range s.Pos {
		// int の幅はマシンで変わりうるので、int64 に固定する
		buf = binary.LittleEndian.AppendUint64(buf, uint64(int64(p)))
	}
	return sha256.Sum256(buf)
}

// Replay は入力の記録だけからサーバの状態を再現します。
// 新しいサーバを作り、tick 0 から ticks-1 まで、各 tick でその tick の入力を
// Receive してから Step します。log は Tick の昇順に並んでいます。
// これは, サーバが不正していないかを調査する第3者用の関数
func Replay(players int, log []LoggedInput, ticks uint64) State {
	return replayEach(State{Pos: make([]int, players)}, log, ticks, nil)
}

// ReplayFrom は Replay を途中の状態から始めます（発展C）。
// start の状態から、各 tick でその tick の入力を Receive してから Step し、
// Tick が end になったところの状態を返します。start は書き換えません。
//
// log は Tick の昇順で、すべて start.Tick <= Tick < end、Player が範囲内である必要があります。
// 満たさない記録は error にします。範囲の外の入力を黙って読み飛ばすと、
// 「入力を記録から消す」不正と区別がつかなくなるためです。
func ReplayFrom(start State, log []LoggedInput, end uint64) (State, error) {
	if end < start.Tick {
		return State{}, fmt.Errorf("end %d が開始の tick %d より前", end, start.Tick)
	}
	if err := checkLog(log, len(start.Pos), start.Tick, end); err != nil {
		return State{}, err
	}
	return replayEach(start, log, end, nil), nil
}

// checkLog は、記録が Tick の昇順で、すべて from <= Tick < to、0 <= Player < players かを確かめます。
func checkLog(log []LoggedInput, players int, from, to uint64) error {
	for i, e := range log {
		if e.Tick < from || e.Tick >= to {
			return fmt.Errorf("記録 %d の Tick %d が区間 [%d, %d) の外", i, e.Tick, from, to)
		}
		if i > 0 && e.Tick < log[i-1].Tick {
			return fmt.Errorf("記録 %d の Tick %d が、ひとつ前の %d より小さい", i, e.Tick, log[i-1].Tick)
		}
		if e.In.Player < 0 || e.In.Player >= players {
			return fmt.Errorf("記録 %d の Player %d が範囲の外（players=%d）", i, e.In.Player, players)
		}
	}
	return nil
}

// replayEach は start の状態から end まで Replay と同じ手順で進めながら、途中の状態を visit に渡します。
// visit は start の状態と、各 Step のあとの状態で、合わせて end-start.Tick+1 回呼ばれます。
// 渡す State の Pos はサーバと共有しているので、visit の中で使い切ること。
// log は Tick の昇順で、start.Tick より前の入力を含まないこと（含むと、以後の入力が読まれない）。
func replayEach(start State, log []LoggedInput, end uint64, visit func(State)) State {
	return replayOn(NewServerFrom(start, make([]uint32, len(start.Pos))), log, end, visit).State
}

// replayOn は replayEach と同じ手順で srv を進め、srv を返します。
// srv.LastSeq も記録どおりに更新されるので、検証役は LastSeq も引き継げます（発展D）。
func replayOn(srv *Server, log []LoggedInput, end uint64, visit func(State)) *Server {
	if visit != nil {
		visit(srv.State)
	}
	i := 0
	for t := srv.State.Tick; t < end; t++ {
		for ; i < len(log) && log[i].Tick == t; i++ {
			srv.Receive(log[i].In)
		}
		srv.Step()
		if visit != nil {
			visit(srv.State)
		}
	}
	return srv
}

// ---------- ここから下は完成済み（読むだけでよい） ----------

// Link は片道の回線です。Send したものが Delay tick 後に Deliver で出てきます。
type Link[T any] struct {
	Delay uint64
	q     []timed[T]
}

type timed[T any] struct {
	at uint64
	v  T
}

func (l *Link[T]) Send(now uint64, v T) {
	l.q = append(l.q, timed[T]{at: now + l.Delay, v: v})
}

func (l *Link[T]) Deliver(now uint64) []T {
	var out []T
	i := 0
	for ; i < len(l.q) && l.q[i].at <= now; i++ {
		out = append(out, l.q[i].v)
	}
	l.q = l.q[i:]
	return out
}

// Config は1回の実験の設定です。
type Config struct {
	Players   int
	Delay     uint64 // 片道の遅延（tick）
	Predict   bool
	Reconcile bool
	Ticks     uint64
	// Script は「tick t にプレイヤー p が何を操作するか」を返します。ok=false なら操作なし。
	Script func(t uint64, p int) (dx int, ok bool)

	// HandoverAt > 0 なら、tick HandoverAt の始めにサーバを交代します（発展D）。
	// 新しいサーバには、その時点の State と LastSeq だけを渡します。
	HandoverAt uint64
	// DropInFlight なら、交代の瞬間に上りの回線の中にあった入力を捨てます
	// （古いサーバの宛先に届いて失われる、の再現）。
	DropInFlight bool
}

// Result は実験の結果です。
type Result struct {
	Server  *Server
	Clients []*Client
	Shown   [][]int // Shown[p][t] は tick t の終わりにプレイヤー p の画面に出ている位置
}

// Run は設定どおりにサーバとクライアントを動かします。
func Run(cfg Config) Result {
	srv := NewServer(cfg.Players)
	up := &Link[Input]{Delay: cfg.Delay}
	down := &Link[Snapshot]{Delay: cfg.Delay}
	res := Result{Server: srv, Shown: make([][]int, cfg.Players)}
	for p := 0; p < cfg.Players; p++ {
		res.Clients = append(res.Clients, &Client{ID: p, Predict: cfg.Predict, Reconcile: cfg.Reconcile})
	}
	for t := uint64(0); t < cfg.Ticks; t++ {
		// 0. （発展D）サーバを交代する。古いサーバの inbox は、毎 tick の Step で空になっている
		if cfg.HandoverAt > 0 && t == cfg.HandoverAt {
			srv = NewServerFrom(srv.State, srv.LastSeq)
			res.Server = srv
			if cfg.DropInFlight {
				up.q = nil
			}
		}
		// 1. クライアントが操作を送る
		for p, c := range res.Clients {
			if dx, ok := cfg.Script(t, p); ok {
				up.Send(t, c.MakeInput(dx))
			}
		}
		// 2. サーバが届いた入力を受け取り、1 tick 進めて、状態を配る
		for _, in := range up.Deliver(t) {
			srv.Receive(in)
		}
		down.Send(t, srv.Step())
		// 3. クライアントが届いた状態を反映する
		for _, s := range down.Deliver(t) {
			for _, c := range res.Clients {
				c.OnSnapshot(s)
			}
		}
		// 4. 画面の位置を記録する
		for p, c := range res.Clients {
			res.Shown[p] = append(res.Shown[p], c.Pos)
		}
	}
	return res
}
