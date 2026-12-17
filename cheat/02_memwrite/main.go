// 攻撃②: 動いている OpenTTD のメモリを直接書き換え、会社の資金を変える。
//
// 配布バイナリ（strip 済み）のままで使える。シンボルの代わりに、CompanyProperties の並び
//
//	+0  Money   money          (int64)
//	+8  uint8   money_fraction (+ 詰め物 7 バイト)
//	+16 Money   current_loan   (int64)
//
// を、今の資金と借入額（コンソールの companies で見える値）で探す。
// コマンドを通らないので、書き換えたプロセスだけ状態がずれる。
//
//	memwrite -pid PID -money 100000 -loan 100000             探すだけ
//	memwrite -pid PID -money 100000 -loan 100000 -set 9999999
package main

import (
	"bufio"
	"bytes"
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
	flag.Parse()
	doSet := false
	flag.Visit(func(f *flag.Flag) { doSet = doSet || f.Name == "set" })
	if *pid == 0 {
		flag.Usage()
		os.Exit(2)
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
