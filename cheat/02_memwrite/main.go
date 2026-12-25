// 攻撃⑤⑥: 動いている OpenTTD のメモリを別プロセスから直接書き換える（配布版バイナリ無改変）。
//
// ⑤ 資金（静か）: シンボルを使わず、CompanyProperties の並び
//
//	+0  Money   money          (int64)
//	+8  uint8   money_fraction (+ 詰め物 7 バイト)
//	+16 Money   current_loan   (int64)
//
//	を、今の資金と借入額（コンソールの companies で見える値）で探して上書きする。
//	money は同期シード（_random.state）に影響しないので desync は出ない＝静か。
//
// ⑥ 乱数状態（desync）: 配布ビルドが非 strip なら _random のアドレスを ELF シンボル＋PIE
//	ロード基底から解決し、_random.state(8バイト) を潰す。サーバが配る同期シードが
//	クライアントの計算値と食い違い、次の同期チェックで desync 切断になる。
//
// 書き込みは /proc/PID/mem なので root（または対象の祖先プロセス）が要る。
//
//	memwrite -pid PID -money 100000 -loan 100000             ⑤ 探すだけ
//	memwrite -pid PID -money 100000 -loan 100000 -set 9999999 ⑤ 上書き
//	memwrite -pid PID -seed                                   ⑥ _random を潰す
package main

import (
	"bufio"
	"bytes"
	crand "crypto/rand"
	"debug/elf"
	"encoding/binary"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"
)

type region struct{ start, end uint64 }

func writableRegions(pid int) ([]region, error) {
	f, err := os.Open(fmt.Sprintf("/proc/%d/maps", pid))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rs []region
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 5 || !strings.HasPrefix(fields[1], "rw") {
			continue
		}
		// 会社はヒープ（プール）にある。ファイルのマッピングは見ない。
		if len(fields) > 5 && fields[5] != "[heap]" && !strings.HasPrefix(fields[5], "[anon") {
			continue
		}
		var r region
		if _, err := fmt.Sscanf(fields[0], "%x-%x", &r.start, &r.end); err != nil {
			return nil, err
		}
		rs = append(rs, r)
	}
	return rs, sc.Err()
}

func main() {
	log.SetFlags(0)
	pid := flag.Int("pid", 0, "対象のプロセス（ホスト側の PID）")
	money := flag.Int64("money", 0, "今の資金")
	loan := flag.Int64("loan", 0, "今の借入額")
	set := flag.Int64("set", 0, "書き込む資金（省略時は探すだけ）")
	seed := flag.Bool("seed", false, "⑥: _random.state を壊して desync を起こす（money/loan 不要）")
	flag.Parse()
	doSet := false
	flag.Visit(func(f *flag.Flag) { doSet = doSet || f.Name == "set" })
	if *pid == 0 {
		flag.Usage()
		os.Exit(2)
	}

	// ⑥: _random.state（同期シードそのもの）を壊す。money 探索はせず即終了。
	// アドレス解決は /proc/exe と /proc/maps の読み取りだけで済むので先に表示し、
	// 書き込み（権限が要る）はその後に試す。
	if *seed {
		addr, err := randomAddr(*pid)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("_random @0x%x\n", addr)
		m, err := os.OpenFile(fmt.Sprintf("/proc/%d/mem", *pid), os.O_RDWR, 0)
		if err != nil {
			log.Fatalf("書き込み用に開けない（root か、対象の親/同一UID+ptrace許可が要る）: %v", err)
		}
		defer m.Close()
		var g [8]byte
		if _, err := crand.Read(g[:]); err != nil {
			log.Fatal(err)
		}
		if _, err := m.WriteAt(g[:], int64(addr)); err != nil {
			log.Fatalf("書き込めない: %v", err)
		}
		fmt.Printf("%x に書き換えた → 次の同期チェックで desync\n", g)
		return
	}

	mode := os.O_RDONLY
	if doSet {
		mode = os.O_RDWR
	}
	mem, err := os.OpenFile(fmt.Sprintf("/proc/%d/mem", *pid), mode, 0)
	if err != nil {
		log.Fatalf("メモリを開けない（root か、対象の親プロセスである必要がある）: %v", err)
	}
	defer mem.Close()

	rs, err := writableRegions(*pid)
	if err != nil {
		log.Fatal(err)
	}

	want := binary.LittleEndian.AppendUint64(nil, uint64(*money))
	var hits []uint64
	for _, r := range rs {
		buf := make([]byte, r.end-r.start)
		n, err := mem.ReadAt(buf, int64(r.start))
		if err != nil && n == 0 {
			continue
		}
		buf = buf[:n]
		for off := 0; ; off += 8 {
			i := bytes.Index(buf[off:], want)
			if i < 0 {
				break
			}
			off += i
			if off%8 != 0 {
				off -= off % 8 // 8 バイト境界だけを見る
				continue
			}
			if off+24 <= len(buf) && int64(binary.LittleEndian.Uint64(buf[off+16:])) == *loan {
				hits = append(hits, r.start+uint64(off))
			}
		}
	}

	for _, a := range hits {
		fmt.Printf("候補 0x%x  money=%d loan=%d\n", a, *money, *loan)
	}
	if !doSet {
		fmt.Printf("%d 件\n", len(hits))
		return
	}
	if len(hits) != 1 {
		log.Fatalf("候補が %d 件なので書き込まない。資金と借入額が他と重ならない時に試す", len(hits))
	}
	out := binary.LittleEndian.AppendUint64(nil, uint64(*set))
	if _, err := mem.WriteAt(out, int64(hits[0])); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("0x%x に %d を書いた\n", hits[0], *set)
}

// randomAddr は _random (Randomizer.state[0..1], 計8バイト) の実行時アドレスを返す。
// 配布ビルドは非 strip なので ELF シンボルの静的アドレスを取り、PIE のロード基底を足す。
func randomAddr(pid int) (uint64, error) {
	f, err := elf.Open(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return 0, err
	}
	defer f.Close()
	syms, err := f.Symbols()
	if err != nil {
		return 0, err
	}
	var sv uint64
	found := false
	for _, s := range syms {
		if s.Name == "_random" {
			sv, found = s.Value, true
			break
		}
	}
	if !found {
		return 0, fmt.Errorf("_random シンボルが無い（strip 版ならシグネチャ探索に切替）")
	}
	base, err := pieBase(pid)
	if err != nil {
		return 0, err
	}
	return base + sv, nil // PIE: 先頭 LOAD の vaddr=0 なので 基底+静的アドレス
}

// pieBase は exe が file offset 0 で貼られたマッピングの開始＝PIE のロード基底を返す。
func pieBase(pid int) (uint64, error) {
	target, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return 0, err
	}
	f, err := os.Open(fmt.Sprintf("/proc/%d/maps", pid))
	if err != nil {
		return 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 6 && fields[5] == target && fields[2] == "00000000" {
			var start uint64
			if _, err := fmt.Sscanf(fields[0], "%x-", &start); err != nil {
				return 0, err
			}
			return start, nil
		}
	}
	return 0, fmt.Errorf("exe のマッピングが見つからない")
}
