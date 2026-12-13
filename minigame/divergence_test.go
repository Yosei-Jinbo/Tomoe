package minigame

import "testing"

// 毎 tick 右へ 1（tick 0〜9）の記録。Delay 0 なので、入力 i は tick i に適用される
func rightLog(t *testing.T) []LoggedInput {
	t.Helper()
	log := Run(Config{Players: 1, Delay: 0, Ticks: 20, Script: moveRight10}).Server.Log
	if len(log) != 10 {
		t.Fatalf("記録の長さ = %d、期待は 10", len(log))
	}
	return log
}

func TestDivergenceNone(t *testing.T) {
	log := rightLog(t)
	if tick, ok := FirstDivergence(1, log, log, 20); ok {
		t.Fatalf("同じ記録なのに tick %d で食い違った", tick)
	}
}

// DX を書き換えると、その入力が適用された直後の状態から食い違う
func TestDivergenceFlippedInput(t *testing.T) {
	good := rightLog(t)
	bad := append([]LoggedInput(nil), good...)
	bad[6].In.DX = -1 // tick 6 に適用される入力
	tick, ok := FirstDivergence(1, good, bad, 20)
	if !ok || tick != 7 {
		t.Fatalf("食い違い = (%d, %v)、期待は (7, true)", tick, ok)
	}
}

// 入力を1 tick 遅らせると、位置は tick 4 だけ食い違い、tick 5 からまた一致する。
// 状態のハッシュをそのまま並べると最後が一致するので見逃すが、ハッシュチェーンなら見つかる
func TestDivergenceReconverges(t *testing.T) {
	good := rightLog(t)
	bad := append([]LoggedInput(nil), good...)
	bad[3].Tick = 4 // tick 3 の入力を tick 4 に回す（並びは昇順のまま）

	plainGood, plainBad := StateHashes(1, good, 20), StateHashes(1, bad, 20)
	if plainGood[4] == plainBad[4] || plainGood[5] != plainBad[5] {
		t.Fatal("前提が崩れている：tick 4 だけ食い違うはず")
	}
	if _, ok := FirstMismatch(plainGood, plainBad); ok {
		t.Fatal("状態のハッシュをそのまま並べた列では、最後が一致して見逃すはず")
	}

	tick, ok := FirstDivergence(1, good, bad, 20)
	if !ok || tick != 4 {
		t.Fatalf("食い違い = (%d, %v)、期待は (4, true)", tick, ok)
	}
}

// 記録を書き換えても、状態が変わらなければ食い違いにはならない（比べているのは状態）
func TestDivergenceClampedForgery(t *testing.T) {
	good := rightLog(t)
	bad := append([]LoggedInput(nil), good...)
	bad[2].In.DX = 5 // Apply で +1 に丸められる
	if tick, ok := FirstDivergence(1, good, bad, 20); ok {
		t.Fatalf("状態は同じなのに tick %d で食い違った", tick)
	}
}

// 途中の値だけでたらめな主張でも、返る tick の前は一致、その tick は食い違い
func TestCheckClaimGarbageInMiddle(t *testing.T) {
	good := rightLog(t)
	bad := append([]LoggedInput(nil), good...)
	bad[8].In.DX = 0
	claimed := HashChain(StateCommits(1, bad, 20))
	claimed[2][0] ^= 1 // tick 2 の値も壊す
	own := HashChain(StateCommits(1, good, 20))

	tick, ok := CheckClaim(1, good, 20, claimed)
	if !ok {
		t.Fatal("食い違いを見逃した")
	}
	if own[tick] == claimed[tick] || (tick > 0 && own[tick-1] != claimed[tick-1]) {
		t.Fatalf("tick %d の前後が「一致」「食い違い」になっていない", tick)
	}
}
