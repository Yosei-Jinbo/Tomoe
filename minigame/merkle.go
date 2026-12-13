package minigame

import (
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

// ---------- 発展A2：状態を Merkle Tree にする ----------
//
// 並べ方（どのマシンでも同じ値になるよう固定する）
//   葉：  SHA-256(0x00 ‖ Pos[i] を int64 として8バイト LE)
//   節：  SHA-256(0x01 ‖ 左 ‖ 右)
//   空き：葉の数を2のべき乗まで切り上げ、足りない分は SHA-256(0x02)
//   状態のコミットメント：SHA-256(Tick 8バイト LE ‖ n 8バイト LE ‖ 根)

var emptyLeaf = sha256.Sum256([]byte{0x02})

func leafHash(v int) [32]byte {
	var buf [9]byte
	buf[0] = 0x00
	binary.LittleEndian.PutUint64(buf[1:], uint64(int64(v)))
	return sha256.Sum256(buf[:])
}

func nodeHash(l, r [32]byte) [32]byte {
	var buf [65]byte
	buf[0] = 0x01
	copy(buf[1:33], l[:])
	copy(buf[33:], r[:])
	return sha256.Sum256(buf[:])
}

// treeSize は n 以上の最小の2のべき乗です（n=0 なら 1）。
func treeSize(n int) int {
	size := 1
	for size < n {
		size *= 2
	}
	return size
}

// depth は根までの段数で、正しい証明の長さと同じです。
func depth(n int) int {
	d := 0
	for s := treeSize(n); s > 1; s /= 2 {
		d++
	}
	return d
}

// levels は木の各段を、葉の段から根の段まで返します。
func levels(pos []int) [][][32]byte {
	level := make([][32]byte, treeSize(len(pos)))
	for i := range level {
		if i < len(pos) {
			level[i] = leafHash(pos[i])
		} else {
			level[i] = emptyLeaf
		}
	}
	out := [][][32]byte{level}
	for len(level) > 1 {
		next := make([][32]byte, len(level)/2)
		for i := range next {
			next[i] = nodeHash(level[2*i], level[2*i+1])
		}
		out = append(out, next)
		level = next
	}
	return out
}

// MerkleRoot は全員の位置から根を計算します。
func MerkleRoot(pos []int) [32]byte {
	ls := levels(pos)
	return ls[len(ls)-1][0]
}

func commitment(tick uint64, n int, root [32]byte) [32]byte {
	var buf [48]byte
	binary.LittleEndian.PutUint64(buf[0:], tick)
	binary.LittleEndian.PutUint64(buf[8:], uint64(n))
	copy(buf[16:], root[:])
	return sha256.Sum256(buf[:])
}

// Commit は状態のコミットメントです。発展A2 では Hash の代わりにこれを使います。
// 呼ぶたびに木の全体を作り直します（この規模では十分速いため）。
func (s State) Commit() [32]byte {
	return commitment(s.Tick, len(s.Pos), MerkleRoot(s.Pos))
}

// Prove は葉 i の証明（下の段から順に、兄弟のハッシュ）を返します。
// i は 0 <= i < len(pos) であること（自分のデータに使う関数なので、範囲外は panic）。
func Prove(pos []int, i int) [][32]byte {
	ls := levels(pos)
	proof := make([][32]byte, 0, len(ls)-1)
	for _, level := range ls[:len(ls)-1] {
		proof = append(proof, level[i^1]) // i の最下位ビットを反転すると兄弟
		i /= 2
	}
	return proof
}

// rootFromProof は、葉のハッシュと証明から根を計算し直します。
// 確かめるとき（VerifyProof）と、葉を書き換えて新しい根を出すとき（NextCommit）の両方で使います。
func rootFromProof(i int, leaf [32]byte, proof [][32]byte) [32]byte {
	h := leaf
	for _, sib := range proof {
		if i%2 == 0 {
			h = nodeHash(h, sib) // 自分が左
		} else {
			h = nodeHash(sib, h) // 自分が右
		}
		i /= 2
	}
	return h
}

// VerifyProof は「n 人の状態の根 root で、プレイヤー i の位置は value」を確かめます。
// 証明は相手から受け取るものなので、添字と長さも確かめます。
func VerifyProof(root [32]byte, n, i, value int, proof [][32]byte) bool {
	if i < 0 || i >= n || len(proof) != depth(n) {
		return false
	}
	return rootFromProof(i, leafHash(value), proof) == root
}

// ---------- 1 tick だけの判定 ----------

// InputsAt は、記録のうち tick t に適用された入力を、適用された順に返します。
func InputsAt(log []LoggedInput, t uint64) []Input {
	var out []Input
	for _, l := range log {
		if l.Tick == t {
			out = append(out, l.In)
		}
	}
	return out
}

// Dispute は、二分探索で絞り込んだあと判定役が受け取るものです。
type Dispute struct {
	Tick   uint64     // 両者が合意している tick a
	N      int        // プレイヤー数
	Agreed [32]byte   // 両者が合意している C[a]
	Root   [32]byte   // C[a] の中の根（開示してもらう）
	Inputs []Input    // tick a に適用された入力（Log から）
	Pos    int        // 入力したプレイヤーの、tick a での位置
	Proof  [][32]byte // Pos の、Root に対する証明
}

// NextCommit は、tick a の状態から1回だけ Step した正しい C[a+1] を計算します。
// 状態の全体は使わず、入力したプレイヤーの葉と証明だけで計算します。
// 今は「tick a の入力が1人分だけ（同じ人の複数の入力は可）」の場合に限ります。
func NextCommit(d Dispute) ([32]byte, error) {
	var zero [32]byte
	if commitment(d.Tick, d.N, d.Root) != d.Agreed {
		return zero, errors.New("開示された根が、合意した C[a] と合わない")
	}
	if len(d.Inputs) == 0 {
		return commitment(d.Tick+1, d.N, d.Root), nil // 位置は変わらず、Tick だけ進む
	}
	p := d.Inputs[0].Player
	for _, in := range d.Inputs {
		if in.Player != p {
			return zero, errors.New("1 tick に複数人の入力がある場合は、まだ扱えない")
		}
	}
	if !VerifyProof(d.Root, d.N, p, d.Pos, d.Proof) {
		return zero, errors.New("位置の証明が、合意した根と合わない")
	}
	pos := d.Pos
	for _, in := range d.Inputs {
		pos = Apply(pos, in) // サーバと同じルール
	}
	return commitment(d.Tick+1, d.N, rootFromProof(p, leafHash(pos), d.Proof)), nil
}

// Judge は、サーバが主張する C[a+1] が正しいかを返します。
func Judge(d Dispute, claimed [32]byte) (bool, error) {
	want, err := NextCommit(d)
	if err != nil {
		return false, err
	}
	return want == claimed, nil
}
