package minigame

import "testing"

// 10 tick のあいだ、毎 tick 右へ 1 動かす操作
func moveRight10(t uint64, p int) (int, bool) {
	if p == 0 && t < 10 {
		return +1, true
	}
	return 0, false
}

// 課題1・2：サーバが入力を適用し、不正な入力は丸める
func TestServerIsAuthoritative(t *testing.T) {
	r := Run(Config{Players: 1, Delay: 0, Ticks: 20, Script: moveRight10})
	if got := r.Server.State.Pos[0]; got != 10 {
		t.Fatalf("サーバ上の位置 = %d、期待は 10", got)
	}
	if got := r.Server.State.Tick; got != 20 {
		t.Fatalf("Tick = %d、期待は 20", got)
	}
	cheat := func(t uint64, p int) (int, bool) { return 100, t == 0 }
	r = Run(Config{Players: 1, Delay: 0, Ticks: 5, Script: cheat})
	if got := r.Server.State.Pos[0]; got != 1 {
		t.Fatalf("DX=100 を送ったときの位置 = %d、期待は 1（サーバが丸める）", got)
	}
}

// 課題2：予測なしだと、往復の遅延ぶん画面が遅れる
func TestNaiveClientLags(t *testing.T) {
	r := Run(Config{Players: 1, Delay: 5, Ticks: 40, Script: moveRight10})
	shown := r.Shown[0]
	if shown[9] != 0 {
		t.Fatalf("tick 9 の画面 = %d、期待は 0（まだ返事が届いていない）", shown[9])
	}
	if shown[10] != 1 {
		t.Fatalf("tick 10 の画面 = %d、期待は 1（往復 10 tick 遅れで届く）", shown[10])
	}
	if shown[39] != 10 {
		t.Fatalf("最後の画面 = %d、期待は 10", shown[39])
	}
}

// 課題3：予測だけだと、サーバの古い状態で上書きされて画面が戻る
func TestPredictionAloneSnapsBack(t *testing.T) {
	r := Run(Config{Players: 1, Delay: 5, Ticks: 40, Predict: true, Script: moveRight10})
	shown := r.Shown[0]
	if shown[4] != 5 {
		t.Fatalf("tick 4 の画面 = %d、期待は 5（予測ですぐ動く）", shown[4])
	}
	back := false
	for i := 1; i < len(shown); i++ {
		if shown[i] < shown[i-1] {
			back = true
		}
	}
	if !back {
		t.Fatalf("画面が一度も戻らなかった。予測だけなら戻るはず: %v", shown)
	}
	if shown[39] != 10 {
		t.Fatalf("最後の画面 = %d、期待は 10", shown[39])
	}
}

// 課題4：予測＋やり直しなら、すぐ動き、戻らない
func TestReconciliationIsSmooth(t *testing.T) {
	r := Run(Config{Players: 1, Delay: 5, Ticks: 40, Predict: true, Reconcile: true, Script: moveRight10})
	shown := r.Shown[0]
	for i := 0; i < 10; i++ {
		if shown[i] != i+1 {
			t.Fatalf("tick %d の画面 = %d、期待は %d: %v", i, shown[i], i+1, shown)
		}
	}
	for i := 10; i < len(shown); i++ {
		if shown[i] != 10 {
			t.Fatalf("tick %d の画面 = %d、期待は 10: %v", i, shown[i], shown)
		}
	}
}

// 2人が別々に動く操作
func twoPlayers(t uint64, p int) (int, bool) {
	switch p {
	case 0:
		return +1, t%2 == 0
	default:
		return -1, t%3 == 0
	}
}

// 課題5：同じ状態は同じハッシュ、違う状態は違うハッシュ
func TestHash(t *testing.T) {
	a := State{Tick: 3, Pos: []int{1, -2}}
	b := State{Tick: 3, Pos: []int{1, -2}}
	if a.Hash() != b.Hash() {
		t.Fatal("同じ状態なのにハッシュが違う")
	}
	for _, c := range []State{
		{Tick: 4, Pos: []int{1, -2}},
		{Tick: 3, Pos: []int{1, -3}},
		{Tick: 3, Pos: []int{-2, 1}},
	} {
		if a.Hash() == c.Hash() {
			t.Fatalf("違う状態なのにハッシュが同じ: %+v", c)
		}
	}
}

// 課題5：入力の記録だけから、同じ状態を再現できる。記録を書き換えると見破れる
func TestReplayReproducesState(t *testing.T) {
	r := Run(Config{Players: 2, Delay: 3, Ticks: 30, Predict: true, Reconcile: true, Script: twoPlayers})
	srv := r.Server
	if len(srv.Log) == 0 {
		t.Fatal("Log が空。Step で記録しているか確認")
	}
	got := Replay(2, srv.Log, srv.State.Tick)
	if got.Hash() != srv.State.Hash() {
		t.Fatalf("リプレイ結果 %+v が本番 %+v と一致しない", got, srv.State)
	}
	forged := append([]LoggedInput(nil), srv.Log...)
	forged[2].In.DX = -forged[2].In.DX
	if Replay(2, forged, srv.State.Tick).Hash() == srv.State.Hash() {
		t.Fatal("記録を書き換えたのにハッシュが一致してしまった")
	}
}
