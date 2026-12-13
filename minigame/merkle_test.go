package minigame

import "testing"

func TestMerkleRootChanges(t *testing.T) {
	a := []int{1, 2, 3}
	if MerkleRoot(a) != MerkleRoot([]int{1, 2, 3}) {
		t.Fatal("同じ位置なのに根が違う")
	}
	if MerkleRoot(a) == MerkleRoot([]int{1, 2, 4}) {
		t.Fatal("1人の位置を変えたのに根が同じ")
	}
	if MerkleRoot(a) == MerkleRoot([]int{2, 1, 3}) {
		t.Fatal("位置を入れ替えたのに根が同じ")
	}
	// 3人の木の空きの葉は H(0x02) なので、4人目が 0 の木とは根が違う
	if MerkleRoot(a) == MerkleRoot([]int{1, 2, 3, 0}) {
		t.Fatal("空きの葉と、位置 0 の葉が区別できていない")
	}
	if (State{Tick: 3, Pos: a}).Commit() == (State{Tick: 4, Pos: a}).Commit() {
		t.Fatal("Tick が違うのにコミットメントが同じ")
	}
}

func TestProofRoundTrip(t *testing.T) {
	for n := 1; n <= 9; n++ {
		pos := make([]int, n)
		for i := range pos {
			pos[i] = i*7 - 3
		}
		root := MerkleRoot(pos)
		for i := 0; i < n; i++ {
			proof := Prove(pos, i)
			if !VerifyProof(root, n, i, pos[i], proof) {
				t.Fatalf("n=%d i=%d：正しい証明が通らない", n, i)
			}
			if VerifyProof(root, n, i, pos[i]+1, proof) {
				t.Fatalf("n=%d i=%d：違う値で証明が通った", n, i)
			}
			for j := 0; j < n; j++ {
				if j != i && VerifyProof(root, n, j, pos[i], proof) {
					t.Fatalf("n=%d：葉 %d の証明が、添字 %d で通った", n, i, j)
				}
			}
		}
	}
}

func TestProofRejectsMalformed(t *testing.T) {
	pos := []int{4, -1, 0, 9, 2}
	root := MerkleRoot(pos)
	proof := Prove(pos, 1)
	if len(proof) != 3 {
		t.Fatalf("5人（葉 8 つ）の証明の長さ = %d、期待は 3", len(proof))
	}
	longer := append(append([][32]byte(nil), proof...), emptyLeaf)
	if VerifyProof(root, 5, 1, -1, longer) {
		t.Fatal("長すぎる証明が通った")
	}
	if VerifyProof(root, 5, 1, -1, proof[:2]) {
		t.Fatal("短すぎる証明が通った")
	}
	for _, i := range []int{-1, 5, 7} {
		if VerifyProof(root, 5, i, -1, proof) {
			t.Fatalf("範囲外の添字 %d で通った", i)
		}
	}
}

// 文書の「例で追う」と同じ筋書き：3人で 4 tick、サーバは tick 2 → 3 の Step で
// 入力なしにプレイヤー1の位置を 5 に書き換える
func TestJudgeEndToEnd(t *testing.T) {
	const n, T = 3, 4
	log := []LoggedInput{
		{Tick: 0, In: Input{Player: 0, Seq: 1, DX: +1}},
		{Tick: 1, In: Input{Player: 1, Seq: 1, DX: -1}},
		{Tick: 2, In: Input{Player: 2, Seq: 1, DX: +1}},
		{Tick: 3, In: Input{Player: 0, Seq: 2, DX: +1}},
	}
	var honest []State
	replayEach(State{Pos: make([]int, n)}, log, T, func(s State) {
		honest = append(honest, State{Tick: s.Tick, Pos: append([]int(nil), s.Pos...)})
	})
	if got := honest[2].Pos; got[0] != 1 || got[1] != -1 || got[2] != 0 {
		t.Fatalf("tick 2 の状態 = %v、期待は [1 -1 0]", got)
	}

	// サーバの不正な状態の列と、そこから作ったチェーン
	server := make([]State, len(honest))
	for i, s := range honest {
		server[i] = State{Tick: s.Tick, Pos: append([]int(nil), s.Pos...)}
		if s.Tick >= 3 {
			server[i].Pos[1] = 5
		}
	}
	var serverC [][32]byte
	for _, s := range server {
		serverC = append(serverC, s.Commit())
	}
	serverH := HashChain(serverC)

	// [3][4] 検証役がリプレイし、二分探索で tick 3 まで絞る
	tick, ok := CheckClaim(n, log, T, serverH)
	if !ok || tick != 3 {
		t.Fatalf("食い違い = (%d, %v)、期待は (3, true)", tick, ok)
	}
	a := tick - 1
	ownC := StateCommits(n, log, T)
	ownH := HashChain(ownC)

	// [5] 判定役の手順 1・2：チェーンから C[a] と C'[a+1] を取り出して確かめる
	if ChainNext(serverH[a-1], serverC[a]) != ownH[a] {
		t.Fatal("サーバが開示した C[a] が、合意した H[a] と合わない")
	}
	if ChainNext(ownH[a], serverC[a+1]) != serverH[a+1] {
		t.Fatal("サーバが開示した C'[a+1] が、サーバ自身の H'[a+1] と合わない")
	}

	// 手順 3・4：tick a の入力と、入力した人の葉と証明
	inputs := InputsAt(log, a)
	p := inputs[0].Player
	posA := honest[a].Pos
	proof := Prove(posA, p)
	if len(proof) != 2 || proof[0] != emptyLeaf {
		t.Fatalf("プレイヤー2の証明は [E, N01] のはず: 長さ %d", len(proof))
	}
	d := Dispute{
		Tick:   a,
		N:      n,
		Agreed: serverC[a],
		Root:   MerkleRoot(posA),
		Inputs: inputs,
		Pos:    posA[p],
		Proof:  proof,
	}

	// 手順 5・6：1回の Step だけで判定する
	if ok, err := Judge(d, serverC[a+1]); err != nil || ok {
		t.Fatalf("サーバの不正な C'[a+1] を退けなかった: ok=%v err=%v", ok, err)
	}
	if ok, err := Judge(d, ownC[a+1]); err != nil || !ok {
		t.Fatalf("正しい C[a+1] が通らなかった: ok=%v err=%v", ok, err)
	}
}

func TestJudgeRejectsBadOpening(t *testing.T) {
	pos := []int{1, -1, 0}
	root := MerkleRoot(pos)
	base := Dispute{
		Tick:   2,
		N:      3,
		Agreed: State{Tick: 2, Pos: pos}.Commit(),
		Root:   root,
		Inputs: []Input{{Player: 2, Seq: 1, DX: +1}},
		Pos:    0,
		Proof:  Prove(pos, 2),
	}
	if _, err := NextCommit(base); err != nil {
		t.Fatalf("正しい開示でエラー: %v", err)
	}

	cases := map[string]func(d *Dispute){
		"合意と違う根":        func(d *Dispute) { d.Root = MerkleRoot([]int{1, 5, 0}) },
		"合意と違う Tick":    func(d *Dispute) { d.Tick = 3 },
		"嘘の位置":          func(d *Dispute) { d.Pos = 7 },
		"壊れた証明":         func(d *Dispute) { d.Proof = [][32]byte{emptyLeaf, emptyLeaf} },
		"範囲外のプレイヤー":     func(d *Dispute) { d.Inputs = []Input{{Player: 3, DX: +1}} },
		"負のプレイヤー番号":     func(d *Dispute) { d.Inputs = []Input{{Player: -1, DX: +1}} },
		"1 tick に2人の入力": func(d *Dispute) { d.Inputs = append(d.Inputs, Input{Player: 0, DX: +1}) },
	}
	for name, mutate := range cases {
		d := base
		mutate(&d)
		if _, err := NextCommit(d); err == nil {
			t.Errorf("%s：エラーにならなかった", name)
		}
	}

	// 入力がない tick は、根はそのままで Tick だけ進む
	empty := base
	empty.Inputs = nil
	got, err := NextCommit(empty)
	if err != nil || got != (State{Tick: 3, Pos: pos}).Commit() {
		t.Fatalf("入力なしの tick の C[a+1] が違う: err=%v", err)
	}
}
