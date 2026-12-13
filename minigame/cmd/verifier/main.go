// Command verifier はサーバから区間を受け取り、リプレイして確かめます（発展C）。
//
//	run-on m720q ./cmd/verifier -server 192.168.0.13:40001
//
// 区間ごとに「一致／食い違い」と、リプレイが本番の何倍の速さだったかを出力します。
// 食い違ったら、サーバに H[t] を問い合わせて二分探索し、どの tick の Step が誤りかまで絞ります。
//
// 発展D：-checkpoint を指定すると、区間を確かめるたびに、その終わりの状態を書き出します。
// 新しいサーバはこれを -resume で読んで続きを動かし、新しい検証役も -resume で続きを確かめます。
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"minigame"
)

type answer struct {
	tick  uint64
	hash  [32]byte
	known bool
}

func main() {
	server := flag.String("server", "127.0.0.1:40001", "サーバの公開アドレス（サーバの -publish）")
	players := flag.Int("players", 1, "プレイヤーの数。最初の状態はこれとルールだけで決め、サーバからは受け取らない")
	interval := flag.Duration("tick", 50*time.Millisecond, "本番の 1 tick の長さ（リプレイの速さを比べるのに使う）")
	checkpoint := flag.String("checkpoint", "", "区間を確かめるたびに、その終わりの状態を書き出すファイル（発展D）")
	resume := flag.String("resume", "", "このチェックポイントから検証を続ける（発展D）。プレイヤー数もここから決まる")
	flag.Parse()
	if *players < 1 || *players > minigame.MaxPlayers {
		log.Fatalf("-players は 1〜%d", minigame.MaxPlayers)
	}

	v := minigame.NewVerifier(*players)
	if *resume != "" {
		b, err := os.ReadFile(*resume)
		if err != nil {
			log.Fatal(err)
		}
		cp, err := minigame.DecodeCheckpoint(b)
		if err != nil {
			log.Fatalf("%s: %v", *resume, err)
		}
		if !cp.Consistent() {
			log.Fatalf("%s: 状態とハッシュチェーンが合いません", *resume)
		}
		v = minigame.NewVerifierFrom(cp)
		*players = len(cp.State.Pos)
		log.Printf("%s から続けます: tick=%d 位置=%v", *resume, cp.State.Tick, cp.State.Pos)
	}

	conn, err := net.Dial("tcp", *server)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	log.Printf("サーバ %v に接続しました。players=%d", conn.RemoteAddr(), *players)

	segs := make(chan minigame.Segment, 16)
	answers := make(chan answer)
	errc := make(chan error, 1)
	go readLoop(conn, segs, answers, errc)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)

	w := bufio.NewWriter(conn)
	var (
		checked   int           // 一致した区間の数
		replayed  time.Duration // リプレイにかかった時間の合計
		simulated time.Duration // その区間の本番の時間の合計
	)
	summary := func() {
		fmt.Printf("一致した区間=%d、最後に確かめた状態: tick=%d 位置=%v\n", checked, v.State.Tick, v.State.Pos)
		fmt.Printf("  H[%d] = %x\n", v.State.Tick, v.Chain)
		if replayed > 0 {
			fmt.Printf("  リプレイ %v（本番 %v の %.0f 倍の速さ）\n", replayed, simulated, float64(simulated)/float64(replayed))
		}
	}

	for {
		var seg minigame.Segment
		select {
		case seg = <-segs:
		case err := <-errc:
			log.Printf("接続が切れました: %v", err)
			summary()
			return
		case <-sig:
			summary()
			return
		}

		start := time.Now()
		verdict, err := v.Check(seg)
		took := time.Since(start)
		if errors.Is(err, minigame.ErrStartMismatch) {
			fmt.Printf("区間 [%d, %d) 拒否: サーバの H[%d] が、確かめ済みのチェーンと合いません（過去が書き換えられた）\n",
				seg.From, seg.To, seg.From)
			summary()
			os.Exit(1)
		}
		if err != nil {
			fmt.Printf("区間 [%d, %d) 拒否: %v\n", seg.From, seg.To, err)
			summary()
			os.Exit(1)
		}

		real := time.Duration(seg.To-seg.From) * *interval
		if verdict.OK {
			checked++
			replayed += took
			simulated += real
			fmt.Printf("区間 [%6d, %6d) 一致      入力 %4d 個  リプレイ %9v（本番 %v の %.0f 倍）\n",
				seg.From, seg.To, len(seg.Log), took.Round(time.Microsecond), real, float64(real)/float64(took))
			if *checkpoint != "" {
				if err := writeCheckpoint(*checkpoint, v.Checkpoint()); err != nil {
					log.Printf("チェックポイントの書き出し: %v", err)
				}
			}
			continue
		}

		// 食い違い：サーバに H[t] を問い合わせて、二分探索で tick を絞る
		fmt.Printf("区間 [%6d, %6d) 食い違い  サーバの H[%d] = %x…、自分で計算した値 = %x…\n",
			seg.From, seg.To, seg.To, seg.EndHash[:4], verdict.Own[len(verdict.Own)-1][:4])
		queries := 0
		own := func(t uint64) [32]byte { return verdict.Own[t-seg.From] }
		theirs := func(t uint64) ([32]byte, error) {
			queries++
			if err := minigame.WriteFrame(w, minigame.EncodeQuery(t)); err != nil {
				return [32]byte{}, err
			}
			if err := w.Flush(); err != nil {
				return [32]byte{}, err
			}
			timeout := time.After(5 * time.Second)
			for {
				select {
				case a := <-answers:
					if a.tick != t || !a.known {
						return [32]byte{}, fmt.Errorf("H[%d] を問い合わせたが、答えは tick=%d known=%v", t, a.tick, a.known)
					}
					return a.hash, nil
				case <-segs:
					// 待つあいだに届いた次の区間は捨てる（このあと止まるので確かめない）。
					// 受け取らないと readLoop が詰まり、答えも届かなくなる
				case err := <-errc:
					return [32]byte{}, err
				case <-timeout:
					return [32]byte{}, errors.New("5 秒待っても答えが来ない")
				}
			}
		}
		t, err := minigame.Bisect(seg.From, seg.To, own, theirs)
		if err != nil {
			fmt.Printf("  二分探索に失敗: %v（サーバが答えないこと自体が、異議の材料になる）\n", err)
			summary()
			os.Exit(1)
		}
		// 記録どおりに tick t まで進めた状態（seg.Log は Check で確かめ済みなので、tick t より前だけ渡す）
		upTo := slices.IndexFunc(seg.Log, func(e minigame.LoggedInput) bool { return e.Tick >= t })
		if upTo < 0 {
			upTo = len(seg.Log)
		}
		honest, err := minigame.ReplayFrom(v.State, seg.Log[:upTo], t)
		if err != nil {
			log.Fatalf("自分のリプレイに失敗: %v", err) // 起きないはず
		}
		fmt.Printf("  二分探索（問い合わせ %d 回）: H[%d] は一致、H[%d] で食い違い\n", queries, t-1, t)
		fmt.Printf("  → tick %d → %d の Step が誤り。tick %d に記録された入力: %v\n",
			t-1, t, t-1, minigame.InputsAt(seg.Log, t-1))
		fmt.Printf("  → 記録どおりなら tick %d の位置は %v\n", t, honest.Pos)
		summary()
		os.Exit(1)
	}
}

// writeCheckpoint は、一時ファイルに書いてから名前を替えます。
// 書いている途中で止まっても、前のチェックポイントが壊れずに残ります。
func writeCheckpoint(path string, cp minigame.Checkpoint) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, minigame.EncodeCheckpoint(cp), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// readLoop はサーバからのメッセージを読み、区間と答えをそれぞれのチャネルへ渡します。
func readLoop(conn net.Conn, segs chan<- minigame.Segment, answers chan<- answer, errc chan<- error) {
	r := bufio.NewReader(conn)
	for {
		b, err := minigame.ReadFrame(r)
		if err != nil {
			errc <- err
			return
		}
		t, err := minigame.PeekType(b)
		if err != nil {
			errc <- err
			return
		}
		switch t {
		case minigame.MsgSegment:
			seg, err := minigame.DecodeSegment(b)
			if err != nil {
				errc <- err
				return
			}
			segs <- seg
		case minigame.MsgAnswer:
			tick, hash, known, err := minigame.DecodeAnswer(b)
			if err != nil {
				errc <- err
				return
			}
			answers <- answer{tick: tick, hash: hash, known: known}
		default:
			errc <- fmt.Errorf("検証役宛てでないメッセージ type=%d", t)
			return
		}
	}
}
