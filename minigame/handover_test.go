package minigame

import (
	"reflect"
	"testing"
)

// 30 tick のあいだ、毎 tick 右へ 1 動かす
func moveRight30(t uint64, p int) (int, bool) { return +1, p == 0 && t < 30 }

// 発展D：tick 15 で State と LastSeq だけを渡して交代しても、結果は交代しない場合と同じ
func TestHandoverMatches(t *testing.T) {
	cfg := Config{Players: 1, Delay: 5, Predict: true, Reconcile: true, Ticks: 50, Script: moveRight30}
	base := Run(cfg)
	cfg.HandoverAt = 15
	r := Run(cfg)
	if r.Server.State.Hash() != base.Server.State.Hash() {
		t.Fatalf("交代したときの状態 %v、交代しないときは %v", r.Server.State, base.Server.State)
	}
	if !reflect.DeepEqual(r.Shown, base.Shown) {
		t.Fatalf("画面が交代しない場合と違う:\n%v\n%v", r.Shown[0], base.Shown[0])
	}
	if r.Server == base.Server || r.Server.State.Pos[0] != 30 {
		t.Fatalf("交代していないか、位置が 30 でない: %v", r.Server.State)
	}
}

// 発展D：交代の瞬間に回線の中にあった入力が失われると、位置がずれ、画面が戻る
func TestHandoverDropsInFlight(t *testing.T) {
	cfg := Config{Players: 1, Delay: 5, Predict: true, Reconcile: true, Ticks: 50, Script: moveRight30,
		HandoverAt: 15, DropInFlight: true}
	r := Run(cfg)
	// tick 15 の始めに回線の中にあるのは、tick 10〜14 に送った 5 個（片道の遅延と同じ数）
	if got := r.Server.State.Pos[0]; got != 30-5 {
		t.Fatalf("サーバの位置 = %d、期待は 25（5 個の入力が失われる）", got)
	}
	shown := r.Shown[0]
	back := false
	for i := 1; i < len(shown); i++ {
		if shown[i] < shown[i-1] {
			back = true
		}
	}
	if !back || shown[len(shown)-1] != 25 {
		t.Fatalf("画面が戻らなかったか、最後が 25 でない: %v", shown)
	}
}

// 発展D：LastSeq を渡さないと、再送された処理済みの入力を、新しいサーバがもう一度適用する
func TestHandoverNeedsLastSeq(t *testing.T) {
	old := NewServer(1)
	old.DropStale = true
	for seq := uint32(1); seq <= 3; seq++ {
		old.Receive(Input{Seq: seq, DX: 1})
	}
	old.Step() // 位置 3、LastSeq 3。この Snapshot がクライアントに届かなかったとする

	with := NewServerFrom(old.State, old.LastSeq)
	without := NewServerFrom(old.State, make([]uint32, 1))
	for _, srv := range []*Server{with, without} {
		srv.DropStale = true
		for _, seq := range []uint32{2, 3, 4} { // クライアントは返事のない入力を再送する
			srv.Receive(Input{Seq: seq, DX: 1})
		}
		srv.Step()
	}
	if with.State.Pos[0] != 4 || without.State.Pos[0] != 6 {
		t.Fatalf("LastSeq あり = %d（期待 4）、なし = %d（期待 6、2 と 3 を二重に適用）",
			with.State.Pos[0], without.State.Pos[0])
	}
}

// 発展D：巻き戻ったサーバにつなぎ直したとき、覚えておいた入力を送り直せば画面は戻らない
func TestClientRecoversAfterRollback(t *testing.T) {
	run := func(keep int) *Client {
		c := &Client{Predict: true, Reconcile: true, DropStale: true, KeepAcked: keep}
		for range 10 {
			c.MakeInput(+1)
		}
		// 古いサーバは 10 個すべてを処理した（tick 300）
		c.OnSnapshot(Snapshot{Tick: 300, Pos: []int{10}, LastSeq: []uint32{10}})
		// 新しいサーバは、確かめ済みの tick 200（6 個目まで処理済み）から始まる
		c.ResetServer()
		if !c.OnSnapshot(Snapshot{Tick: 201, Pos: []int{6}, LastSeq: []uint32{6}}) {
			t.Fatal("ResetServer のあと、Tick の小さい Snapshot を無視した")
		}
		return c
	}

	lost := run(0)
	if lost.Pos != 6 || lost.Pending() != 0 {
		t.Fatalf("覚えない場合: 画面 = %d（期待 6、戻る）、pending = %d（期待 0）", lost.Pos, lost.Pending())
	}

	kept := run(32)
	if kept.Pos != 10 || seqs(kept.Unacked(32)) != "[7 8 9 10]" {
		t.Fatalf("覚えておく場合: 画面 = %d（期待 10、戻らない）、送り直す入力 = %s（期待 [7 8 9 10]）",
			kept.Pos, seqs(kept.Unacked(32)))
	}
}

// 発展D：検証役のチェックポイントから新しいサーバを始め、別の検証役が続きを確かめる
func TestCheckpointHandover(t *testing.T) {
	const players = 2
	seqs := make([]uint32, players)
	feed := func(srv *Server, tick uint64) {
		for p := range players {
			if dx, ok := zigzag2(tick, p); ok {
				seqs[p]++
				srv.Receive(Input{Player: p, Seq: seqs[p], DX: dx})
			}
		}
	}

	// 古いサーバ：tick 250 まで動いて止まる。検証役は tick 200 までを確かめた
	old := NewServer(players)
	rec := NewRecorder(old.State, 100)
	v := NewVerifier(players)
	var lastSeqAt200 []uint32
	for tick := range uint64(250) {
		feed(old, tick)
		old.Step()
		if old.State.Tick == 200 {
			lastSeqAt200 = append([]uint32(nil), old.LastSeq...)
		}
		if _, seg, ok := rec.AfterStep(old); ok {
			if verdict, err := v.Check(seg); err != nil || !verdict.OK {
				t.Fatalf("古いサーバの区間 [%d, %d) が確かめられない", seg.From, seg.To)
			}
		}
	}

	// チェックポイントをファイルの形にして読み戻す
	cp, err := DecodeCheckpoint(EncodeCheckpoint(v.Checkpoint()))
	if err != nil || !cp.Consistent() {
		t.Fatalf("チェックポイント: err=%v consistent=%v", err, cp.Consistent())
	}
	if cp.State.Tick != 200 || !reflect.DeepEqual(cp.LastSeq, lastSeqAt200) {
		t.Fatalf("チェックポイントの tick=%d LastSeq=%v、期待は 200 と %v", cp.State.Tick, cp.LastSeq, lastSeqAt200)
	}

	// 新しいサーバ：tick 200 から続ける。tick 200〜249 の入力は失われたので、Seq は LastSeq の続きから
	copy(seqs, cp.LastSeq)
	srv := NewServerFrom(cp.State, cp.LastSeq)
	rec2 := NewRecorderAt(cp.State, cp.Chain, 100)
	v2 := NewVerifierFrom(cp)
	for tick := uint64(200); tick < 400; tick++ {
		feed(srv, tick)
		srv.Step()
		if _, seg, ok := rec2.AfterStep(srv); ok {
			if verdict, err := v2.Check(seg); err != nil || !verdict.OK {
				t.Fatalf("新しいサーバの区間 [%d, %d): OK=%v err=%v", seg.From, seg.To, verdict.OK, err)
			}
		}
	}
	if v2.State.Tick != 400 || v2.State.Hash() != srv.State.Hash() {
		t.Fatalf("新しい検証役の状態 %v、サーバは %v", v2.State, srv.State)
	}

	// 位置を書き換えたチェックポイントは整合しない。LastSeq を書き換えても気づけない
	bad := v.Checkpoint()
	bad.State.Pos[0]++
	if bad.Consistent() {
		t.Fatal("位置を書き換えたチェックポイントが整合した")
	}
	bad = v.Checkpoint()
	bad.LastSeq[0] = 0
	if !bad.Consistent() {
		t.Fatal("LastSeq は Commit に入っていないので、書き換えても整合するはず")
	}
}
