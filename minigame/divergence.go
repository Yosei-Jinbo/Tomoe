package minigame

import "crypto/sha256"

// ---------- 発展A：どの tick で食い違ったかを二分探索で見つける ----------

// StateHashes は記録をリプレイし、各 tick の状態のハッシュを返します。
// 戻り値の [t] は Tick が t の状態（t 回 Step したあと）のハッシュで、長さは ticks+1 です。
// tick t に記録された入力は、[t+1] に初めて表れます。
func StateHashes(players int, log []LoggedInput, ticks uint64) [][32]byte {
	return stateDigests(players, log, ticks, State.Hash)
}

// StateCommits は StateHashes と同じ並びで、各 tick の状態のコミットメント C[t]
// （Merkle Tree の根から作る。発展A2）を返します。チェーンにはこちらを使います。
func StateCommits(players int, log []LoggedInput, ticks uint64) [][32]byte {
	return stateDigests(players, log, ticks, State.Commit)
}

// stateDigests は記録をリプレイし、各 tick の状態を f で要約して並べます。
func stateDigests(players int, log []LoggedInput, ticks uint64, f func(State) [32]byte) [][32]byte {
	out := make([][32]byte, 0, ticks+1)
	replayEach(State{Pos: make([]int, players)}, log, ticks, func(s State) { out = append(out, f(s)) })
	return out
}

// HashChain は状態のハッシュの列から、ハッシュチェーンを作ります。
//
//	H[0] = SHA-256(32バイトの 0 ‖ hs[0])
//	H[t] = SHA-256(H[t-1] ‖ hs[t])
//
// H[t] は tick 0〜t のすべての状態に依存するので、一度食い違えば以後ずっと食い違います。
// 状態の要約の作り方（State.Hash でも State.Commit でもよい）には依存しません。
func HashChain(hs [][32]byte) [][32]byte {
	chain := make([][32]byte, len(hs))
	var prev [32]byte
	for t, h := range hs {
		prev = ChainNext(prev, h)
		chain[t] = prev
	}
	return chain
}

// ChainNext はチェーンを1つ進めます：SHA-256(prev ‖ h)。
// 判定役が「H[a] = SHA-256(H[a-1] ‖ C[a])」を確かめるときにも使います。
func ChainNext(prev, h [32]byte) [32]byte {
	var buf [64]byte
	copy(buf[:32], prev[:])
	copy(buf[32:], h[:])
	return sha256.Sum256(buf[:])
}

// FirstMismatch は、同じ長さの2つの列を二分探索し、食い違う添字 t を返します。
//
// 最後の要素が一致していれば、食い違いなしとして ok=false を返します。
// そうでなければ、「t で食い違い、t-1 では一致している（または t=0）」という t を必ず返します。
// 2つの列が正しく計算したハッシュチェーンなら、これは最初に食い違った添字です。
// 相手が主張する列がでたらめでも、返る t の前後が「一致」「食い違い」であることは保たれます。
func FirstMismatch(a, b [][32]byte) (t int, ok bool) {
	n := len(a)
	if n == 0 || a[n-1] == b[n-1] {
		return 0, false
	}
	// 不変条件：lo == 0 か a[lo-1] == b[lo-1]、かつ a[hi] != b[hi]
	lo, hi := 0, n-1
	for lo < hi {
		mid := lo + (hi-lo)/2
		if a[mid] == b[mid] {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo, true
}

// CheckClaim は、サーバが主張するハッシュチェーンを、記録から自分で計算したものと比べ、
// 最初に食い違った tick を返します。食い違いがなければ ok=false です。
// 長さが合わない主張は、それだけで不正とみなし、短いほうの長さを返します。
func CheckClaim(players int, log []LoggedInput, ticks uint64, claimed [][32]byte) (tick uint64, ok bool) {
	own := HashChain(StateCommits(players, log, ticks))
	if len(claimed) != len(own) {
		return uint64(min(len(claimed), len(own))), true
	}
	t, ok := FirstMismatch(own, claimed)
	return uint64(t), ok
}

// FirstDivergence は2つの記録をリプレイし、最初に状態が食い違った tick を返します。
// 食い違いがなければ ok=false です。
func FirstDivergence(players int, good, bad []LoggedInput, ticks uint64) (tick uint64, ok bool) {
	return CheckClaim(players, good, ticks, HashChain(StateCommits(players, bad, ticks)))
}
