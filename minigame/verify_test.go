package minigame

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

// 発展C：途中の状態から始めたリプレイが、最初からのリプレイと一致する
func TestReplayFromMatchesReplay(t *testing.T) {
	r := Run(Config{Players: 2, Delay: 3, Ticks: 40, Predict: true, Reconcile: true, Script: zigzag2})
	log := r.Server.Log
	var before, after []LoggedInput
	for _, e := range log {
		if e.Tick < 15 {
			before = append(before, e)
		} else {
			after = append(after, e)
		}
	}
	mid := Replay(2, before, 15)
	got, err := ReplayFrom(mid, after, 40)
	if err != nil {
		t.Fatal(err)
	}
	if got.Hash() != Replay(2, log, 40).Hash() || got.Hash() != r.Server.State.Hash() {
		t.Fatalf("途中からのリプレイ %v が、最初からのリプレイと一致しない", got)
	}
	if mid.Tick != 15 {
		t.Fatalf("ReplayFrom が start を書き換えた: %v", mid)
	}
}

// 発展C：区間の外の入力を含む記録は、黙って読み飛ばさずに error にする
func TestReplayFromRejectsBadLog(t *testing.T) {
	start := State{Tick: 10, Pos: []int{0}}
	cases := map[string][]LoggedInput{
		"区間より前": {{Tick: 9, In: Input{Seq: 1, DX: 1}}},
		"区間より後": {{Tick: 20, In: Input{Seq: 1, DX: 1}}},
		"昇順でない": {{Tick: 12, In: Input{Seq: 1, DX: 1}}, {Tick: 11, In: Input{Seq: 2, DX: 1}}},
		"範囲外の人": {{Tick: 10, In: Input{Player: 1, Seq: 1, DX: 1}}},
	}
	for name, log := range cases {
		if _, err := ReplayFrom(start, log, 20); err == nil {
			t.Errorf("%s: error にならなかった", name)
		}
	}
}

// simulate はサーバを ticks だけ動かし、区間の列と、各 tick の H を返します。
// cheatAt > 0 なら、Tick が cheatAt になる Step で、入力なしにプレイヤー 0 の位置を +5 する
// （cmd/server の -cheat-at と同じ不正）。
func simulate(players int, ticks, every, cheatAt uint64) (*Server, []Segment, [][32]byte) {
	srv := NewServer(players)
	rec := NewRecorder(srv.State, every)
	chain := [][32]byte{rec.Head()}
	var segs []Segment
	seqs := make([]uint32, players)
	for t := range ticks {
		for p := range players {
			if dx, ok := zigzag2(t, p); ok {
				seqs[p]++
				srv.Receive(Input{Player: p, Seq: seqs[p], DX: dx})
			}
		}
		if cheatAt > 0 && srv.State.Tick+1 == cheatAt {
			srv.State.Pos[0] += 5
		}
		srv.Step()
		h, seg, ok := rec.AfterStep(srv)
		chain = append(chain, h)
		if ok {
			segs = append(segs, seg)
		}
	}
	return srv, segs, chain
}

// 発展C：正直なサーバの区間は、すべて一致する
func TestVerifierAcceptsHonestServer(t *testing.T) {
	srv, segs, _ := simulate(3, 350, 100, 0)
	if len(segs) != 3 || segs[2].From != 200 || segs[2].To != 300 {
		t.Fatalf("区間の切り方がおかしい: %d 個", len(segs))
	}
	v := NewVerifier(3)
	for _, seg := range segs {
		// 通信を通したものとして、書いて読み戻してから渡す
		seg, err := DecodeSegment(EncodeSegment(seg))
		if err != nil {
			t.Fatal(err)
		}
		verdict, err := v.Check(seg)
		if err != nil || !verdict.OK {
			t.Fatalf("区間 [%d, %d): OK=%v err=%v", seg.From, seg.To, verdict.OK, err)
		}
	}
	want := Replay(3, srv.Log, 300)
	if v.State.Hash() != want.Hash() {
		t.Fatalf("検証役の状態 %v、期待は %v", v.State, want)
	}
}

// 発展C：-cheat-at 250 の不正を、区間 [200, 300) で見つけ、二分探索で tick 250 まで絞る
func TestVerifierFindsCheat(t *testing.T) {
	_, segs, chain := simulate(3, 350, 100, 250)
	v := NewVerifier(3)
	for i, seg := range segs {
		verdict, err := v.Check(seg)
		if err != nil {
			t.Fatal(err)
		}
		if i < 2 {
			if !verdict.OK {
				t.Fatalf("不正の前の区間 [%d, %d) が食い違った", seg.From, seg.To)
			}
			continue
		}
		if verdict.OK {
			t.Fatal("不正を含む区間 [200, 300) が一致した")
		}
		queries := 0
		own := func(t uint64) [32]byte { return verdict.Own[t-seg.From] }
		theirs := func(t uint64) ([32]byte, error) { queries++; return chain[t], nil }
		got, err := Bisect(seg.From, seg.To, own, theirs)
		if err != nil || got != 250 {
			t.Fatalf("Bisect = %d, %v、期待は 250", got, err)
		}
		if queries > 7 {
			t.Fatalf("問い合わせ %d 回、期待は log2(100) ≒ 7 回以下", queries)
		}
		if v.State.Tick != 200 {
			t.Fatalf("食い違った区間で状態を進めた: tick %d", v.State.Tick)
		}
		return
	}
	t.Fatal("区間 [200, 300) が来なかった")
}

// 発展C：確かめ済みの過去の書き換え、続いていない区間は受け取らない
func TestVerifierRejectsBrokenChain(t *testing.T) {
	_, segs, _ := simulate(1, 200, 100, 0)

	v := NewVerifier(1)
	bad := segs[0]
	bad.StartHash[0] ^= 1
	if _, err := v.Check(bad); !errors.Is(err, ErrStartMismatch) {
		t.Fatalf("最初の H を変えた区間: err = %v", err)
	}
	if _, err := v.Check(segs[1]); err == nil {
		t.Fatal("tick 100 から始まる区間を、tick 0 の検証役が受け取った")
	}

	// 最初の状態はルールで決まる。プレイヤー数が違えば H[0] も違う
	if _, err := NewVerifier(2).Check(segs[0]); !errors.Is(err, ErrStartMismatch) {
		t.Fatalf("プレイヤー数の違う検証役: err = %v", err)
	}
}

// 発展C：区間・問い合わせ・答えを書いて読み戻すと元に戻り、壊れたものは弾かれる
func TestSegmentWire(t *testing.T) {
	_, segs, _ := simulate(2, 100, 100, 0)
	got, err := DecodeSegment(EncodeSegment(segs[0]))
	if err != nil || !reflect.DeepEqual(got, segs[0]) {
		t.Fatalf("Segment: %v", err)
	}
	if n, err := DecodeQuery(EncodeQuery(123)); err != nil || n != 123 {
		t.Fatalf("Query: %d, %v", n, err)
	}
	h := [32]byte{1, 2, 3}
	if tk, gh, known, err := DecodeAnswer(EncodeAnswer(9, h, true)); err != nil || tk != 9 || gh != h || !known {
		t.Fatalf("Answer: %d %x %v %v", tk, gh, known, err)
	}

	bad := map[string]Segment{
		"長さ 0":  {From: 5, To: 5},
		"長すぎる":  {From: 0, To: MaxSegmentTicks + 1},
		"区間の外":  {From: 0, To: 10, Log: []LoggedInput{{Tick: 10, In: Input{Seq: 1}}}},
		"昇順でない": {From: 0, To: 10, Log: []LoggedInput{{Tick: 3, In: Input{Seq: 1}}, {Tick: 2, In: Input{Seq: 2}}}},
	}
	for name, seg := range bad {
		if _, err := DecodeSegment(EncodeSegment(seg)); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// TCP の枠：書いて読み戻せる。大きすぎる長さは、読む前に弾く
func TestFrame(t *testing.T) {
	var buf bytes.Buffer
	WriteFrame(&buf, EncodeQuery(1))
	WriteFrame(&buf, EncodePing(2))
	for _, want := range [][]byte{EncodeQuery(1), EncodePing(2)} {
		got, err := ReadFrame(&buf)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("ReadFrame = %v, %v", got, err)
		}
	}
	huge := le.AppendUint32(nil, MaxFrame+1)
	if _, err := ReadFrame(bytes.NewReader(huge)); !errors.Is(err, ErrMalformed) {
		t.Fatalf("大きすぎる枠: err = %v", err)
	}
}

// 区間（100 tick）のリプレイの速さ。m720q では次のように測る：
//
//	CGO_ENABLED=0 go test -c -o /tmp/minigame.test . && rsync /tmp/minigame.test m720q:run-on/
//	ssh m720q 'cd run-on && ./minigame.test -test.run "^$" -test.bench ReplaySegment'
//
// ns/op を 100 tick ぶんの本番の時間（50ms × 100 = 5 秒）で割れば、本番の何倍かが分かる。
func BenchmarkReplaySegment(b *testing.B) {
	for _, players := range []int{1, 10, 100} {
		b.Run(fmt.Sprintf("players=%d", players), func(b *testing.B) {
			_, segs, _ := simulate(players, 100, 100, 0)
			seg := segs[0]
			b.ResetTimer()
			for range b.N {
				v := NewVerifier(players)
				if verdict, err := v.Check(seg); err != nil || !verdict.OK {
					b.Fatal("一致しない")
				}
			}
		})
	}
}
