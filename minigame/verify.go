package minigame

import (
	"errors"
	"fmt"
)

// ---------- 発展C：区間ごとの検証 ----------
//
// 「状態のハッシュ」には、各 tick の Commit をつないだハッシュチェーン H[t] を使います。
//
//	H[0] = ChainNext(0, C[0])、H[t] = ChainNext(H[t-1], C[t])
//
// H[From] は tick 0〜From のすべての状態を約束しているので、区間の最初の H を照合すれば、
// サーバが確かめ済みの過去をあとから書き換えていないことも同時に確かめられます。
// 区間の途中の H[t] は、食い違ったときの二分探索で問い合わせます（発展A の方法）。

// Segment は、サーバが区間ごとに検証役へ送るものです。
type Segment struct {
	From, To  uint64        // 状態の Tick が From から To まで進む区間。入力は From <= Tick < To
	StartHash [32]byte      // H[From]：区間の最初の状態までのハッシュチェーン
	Log       []LoggedInput // 区間の入力の記録
	EndHash   [32]byte      // H[To]：区間の最後の状態までのハッシュチェーン
}

// ----- サーバの側 -----

// Recorder はサーバの横で、各 tick のハッシュチェーンを伸ばし、区間を切り出します。
type Recorder struct {
	Every   uint64   // 区間の長さ（tick）
	head    [32]byte // H[今の Tick]
	segFrom uint64   // 今の区間の最初の Tick
	segHead [32]byte // H[segFrom]
	logFrom int      // 今の区間の入力が、Server.Log のどこから始まるか
}

// NewRecorder は、最初の状態 st（ふつうは全員 0 の tick 0）から記録を始めます。
func NewRecorder(st State, every uint64) *Recorder {
	return NewRecorderAt(st, ChainNext([32]byte{}, st.Commit()), every)
}

// NewRecorderAt は、引き継いだ状態 st と、そこまでのチェーン head = H[st.Tick] から
// 記録を続けます（発展D）。最初の区間は st.Tick から始まります。
func NewRecorderAt(st State, head [32]byte, every uint64) *Recorder {
	if every == 0 {
		panic("Recorder: Every must be > 0")
	}
	return &Recorder{Every: every, head: head, segFrom: st.Tick, segHead: head}
}

// Head は今の H[Tick] です。
func (r *Recorder) Head() [32]byte { return r.head }

// AfterStep は srv.Step() のたびに呼びます。新しい H[Tick] を返し、
// 区間の終わりなら、その区間も返します（ok=true）。
func (r *Recorder) AfterStep(srv *Server) (h [32]byte, seg Segment, ok bool) {
	r.head = ChainNext(r.head, srv.State.Commit())
	if srv.State.Tick-r.segFrom < r.Every {
		return r.head, Segment{}, false
	}
	seg = Segment{
		From:      r.segFrom,
		To:        srv.State.Tick,
		StartHash: r.segHead,
		Log:       append([]LoggedInput(nil), srv.Log[r.logFrom:]...),
		EndHash:   r.head,
	}
	r.segFrom, r.segHead, r.logFrom = srv.State.Tick, r.head, len(srv.Log)
	return r.head, seg, true
}

// ----- 検証役の側 -----

// Verifier は区間ごとにサーバの主張を確かめ、確かめた状態を引き継いでいきます。
type Verifier struct {
	State State    // 最後に確かめた区間の終わりの状態
	Chain [32]byte // State までのハッシュチェーン H[State.Tick]
	Prev  [32]byte // H[State.Tick-1]（tick 0 では 32 バイトの 0）。チェックポイントの整合の確認に使う
	// LastSeq は、確かめた記録をリプレイして得た、State の時点の LastSeq です（発展D）。
	// Commit には入っていないので、チェーンでは保証されません。記録が正しいことに頼っています。
	LastSeq []uint32
}

// NewVerifier は、ルールで決まった最初の状態（players 人、全員 0、tick 0）から始めます。
// 最初の状態はサーバから受け取りません。受け取ると、サーバが好きな状態から始められてしまうためです。
func NewVerifier(players int) *Verifier {
	g := State{Pos: make([]int, players)}
	return &Verifier{State: g, Chain: ChainNext([32]byte{}, g.Commit()), LastSeq: make([]uint32, players)}
}

// NewVerifierFrom は、チェックポイントから検証を続けます（発展D：交代したサーバを確かめる）。
func NewVerifierFrom(cp Checkpoint) *Verifier {
	return &Verifier{
		State:   State{Tick: cp.State.Tick, Pos: append([]int(nil), cp.State.Pos...)},
		Chain:   cp.Chain,
		Prev:    cp.Prev,
		LastSeq: append([]uint32(nil), cp.LastSeq...),
	}
}

// Checkpoint は、最後に確かめた状態を、新しいサーバに渡す形で返します（発展D）。
func (v *Verifier) Checkpoint() Checkpoint {
	return Checkpoint{
		State:   State{Tick: v.State.Tick, Pos: append([]int(nil), v.State.Pos...)},
		LastSeq: append([]uint32(nil), v.LastSeq...),
		Chain:   v.Chain,
		Prev:    v.Prev,
	}
}

// Verdict は1つの区間を確かめた結果です。
type Verdict struct {
	OK  bool       // サーバの EndHash が、自分で計算した H[To] と一致したか
	Own [][32]byte // 自分で計算した H[From..To]（長さ To-From+1）。食い違ったときの二分探索に使う
	End State      // 自分で計算した、区間の終わりの状態
}

// ErrStartMismatch は、区間の最初の H が、確かめ済みのチェーンと合わないことを表します。
// サーバが確かめ済みの過去を書き換えたか、別の歴史を主張していることになります。
var ErrStartMismatch = errors.New("区間の最初のハッシュが、確かめ済みのチェーンと合わない")

// Check は区間を確かめます。一致すれば、自分の状態を区間の終わりまで進めます。
// 食い違ったときは状態を進めず、OK=false の Verdict を返します。
// 区間そのものが受け取れない形（続いていない、記録が壊れている）なら error を返します。
func (v *Verifier) Check(seg Segment) (Verdict, error) {
	if seg.From != v.State.Tick {
		return Verdict{}, fmt.Errorf("区間が続いていない: 確かめ済みは tick %d まで、区間は tick %d から", v.State.Tick, seg.From)
	}
	if seg.To <= seg.From || seg.To-seg.From > MaxSegmentTicks {
		return Verdict{}, fmt.Errorf("区間 [%d, %d) の長さが不正", seg.From, seg.To)
	}
	if seg.StartHash != v.Chain {
		return Verdict{}, ErrStartMismatch
	}
	if err := checkLog(seg.Log, len(v.State.Pos), seg.From, seg.To); err != nil {
		return Verdict{}, err
	}

	own := make([][32]byte, 0, seg.To-seg.From+1)
	h := v.Chain
	srv := replayOn(NewServerFrom(v.State, v.LastSeq), seg.Log, seg.To, func(s State) {
		if s.Tick != seg.From { // 最初の状態の H は、確かめ済みの v.Chain
			h = ChainNext(h, s.Commit())
		}
		own = append(own, h)
	})
	if h != seg.EndHash {
		return Verdict{OK: false, Own: own, End: srv.State}, nil
	}
	v.State, v.Chain, v.Prev, v.LastSeq = srv.State, h, own[len(own)-2], srv.LastSeq
	return Verdict{OK: true, Own: own, End: srv.State}, nil
}

// ---------- 発展D：状態の引き継ぎ ----------

// Checkpoint は、新しいサーバに渡す状態です。検証役が最後に確かめた区間の終わりで作ります。
type Checkpoint struct {
	State   State
	LastSeq []uint32 // Commit に入っていない。検証役が記録から計算した値
	Chain   [32]byte // H[State.Tick]：新しいサーバは、このチェーンを伸ばし続ける
	Prev    [32]byte // H[State.Tick-1]（tick 0 では 32 バイトの 0）
}

// Consistent は、State と Chain が食い違っていないか（H[t] = ChainNext(H[t-1], C[t])）を確かめます。
//
// これで分かるのは「State がこのチェーンの値と合っている」ことだけです。
// チェーンそのものが正しい歴史かどうかは、確かめた検証役を信用するしかありません。
// LastSeq は Commit に入っていないので、ここでは何も確かめられません。
func (cp Checkpoint) Consistent() bool {
	return len(cp.LastSeq) == len(cp.State.Pos) && ChainNext(cp.Prev, cp.State.Commit()) == cp.Chain
}

// Bisect は、lo では一致し hi では食い違うと分かっている範囲を、相手の値を問い合わせながら
// 二分探索し、「t-1 では一致、t で食い違い」となる t（lo < t <= hi）を返します。
// 問い合わせは約 log2(hi-lo) 回です。相手の答えがでたらめでも、返る t の前後が
// 「一致」「食い違い」であることは保たれます（FirstMismatch と同じ不変条件）。
func Bisect(lo, hi uint64, own func(uint64) [32]byte, theirs func(uint64) ([32]byte, error)) (uint64, error) {
	if hi <= lo {
		return 0, fmt.Errorf("Bisect: hi %d <= lo %d", hi, lo)
	}
	// 不変条件：lo では一致、hi では食い違い
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		h, err := theirs(mid)
		if err != nil {
			return 0, err
		}
		if h == own(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hi, nil
}
