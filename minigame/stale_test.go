package minigame

import (
	"fmt"
	"testing"
)

// 発展B-2：重複した入力と、追い越された古い入力を捨てる
func TestServerDropsStaleInputs(t *testing.T) {
	feed := func(srv *Server) {
		srv.Receive(Input{Seq: 1, DX: 1})
		srv.Receive(Input{Seq: 1, DX: 1}) // 同じ入力が2回届いた
		srv.Step()
		srv.Receive(Input{Seq: 3, DX: 1})
		srv.Receive(Input{Seq: 2, DX: 1}) // 3 に追い越された 2
		srv.Step()
	}

	naive := NewServer(1)
	feed(naive)
	if naive.State.Pos[0] != 4 || naive.LastSeq[0] != 2 {
		t.Fatalf("捨てない場合: Pos=%d LastSeq=%d、期待は 4 と 2（二重に進み、LastSeq が戻る）",
			naive.State.Pos[0], naive.LastSeq[0])
	}

	srv := NewServer(1)
	srv.DropStale = true
	feed(srv)
	if srv.State.Pos[0] != 2 || srv.LastSeq[0] != 3 || len(srv.Log) != 2 {
		t.Fatalf("捨てる場合: Pos=%d LastSeq=%d len(Log)=%d、期待は 2, 3, 2",
			srv.State.Pos[0], srv.LastSeq[0], len(srv.Log))
	}

	// どちらの場合も、Log からのリプレイは本番と一致する
	for _, s := range []*Server{naive, srv} {
		if Replay(1, s.Log, s.State.Tick).Hash() != s.State.Hash() {
			t.Fatalf("DropStale=%v のとき、リプレイが本番と一致しない", s.DropStale)
		}
	}
}

// 存在しないプレイヤーの入力は捨てる（panic しない）
func TestServerIgnoresUnknownPlayer(t *testing.T) {
	srv := NewServer(1)
	srv.Receive(Input{Player: 5, Seq: 1, DX: 1})
	srv.Receive(Input{Player: -1, Seq: 1, DX: 1})
	srv.Step()
	if len(srv.Log) != 0 || srv.State.Pos[0] != 0 {
		t.Fatalf("存在しないプレイヤーの入力が適用された: %v", srv.Log)
	}
}

// 発展B-2：古い Snapshot で画面が過去に戻らない
func TestClientDropsStaleSnapshot(t *testing.T) {
	snap := func(tick uint64, pos int) Snapshot {
		return Snapshot{Tick: tick, Pos: []int{pos}, LastSeq: []uint32{0}}
	}
	naive := &Client{}
	naive.OnSnapshot(snap(2, 5))
	naive.OnSnapshot(snap(1, 3))
	if naive.Pos != 3 {
		t.Fatalf("捨てない場合の画面 = %d、期待は 3（古い状態に戻る）", naive.Pos)
	}

	c := &Client{DropStale: true}
	if !c.OnSnapshot(snap(2, 5)) {
		t.Fatal("新しい Snapshot が無視された")
	}
	if c.OnSnapshot(snap(1, 3)) || c.OnSnapshot(snap(2, 4)) {
		t.Fatal("古い Snapshot が反映された")
	}
	if c.Pos != 5 {
		t.Fatalf("画面 = %d、期待は 5", c.Pos)
	}
}

// 発展B-2：再送には、まだ処理されていない入力を古いほうから使う（発展D で新しいほうからを改めた）
func TestClientUnacked(t *testing.T) {
	c := &Client{Reconcile: true}
	for range 5 {
		c.MakeInput(+1)
	}
	if got := seqs(c.Unacked(3)); got != "[1 2 3]" {
		t.Fatalf("Unacked(3) = %s、期待は [1 2 3]", got)
	}
	c.OnSnapshot(Snapshot{Tick: 1, Pos: []int{4}, LastSeq: []uint32{4}})
	if got := seqs(c.Unacked(3)); got != "[5]" || c.Pending() != 1 {
		t.Fatalf("Unacked(3) = %s、Pending = %d、期待は [5] と 1", got, c.Pending())
	}
}

func seqs(ins []Input) string {
	var out []uint32
	for _, in := range ins {
		out = append(out, in.Seq)
	}
	return fmt.Sprint(out)
}
