// Command server は minigame のサーバを UDP で動かします（発展B）。
//
//	run-on z440-2 ./cmd/server -addr :40000
//
// 一定の間隔（-tick）ごとに Step し、Snapshot を全クライアントへ送ります。
// Ctrl+C で止めると、Log のリプレイが本番の状態と一致するかを表示します。
//
// 発展C：-publish を指定すると、-segment tick ごとに区間（最初の H、入力の記録、最後の H）を
// TCP で検証役へ配ります。-cheat-at を指定すると、その tick で入力なしに位置を書き換えます。
//
// 発展D：-resume で、検証役が書き出したチェックポイントから続きを動かします。
//
//	run-on m720q ./cmd/server -addr :40000 -publish :40001 -drop-stale -resume checkpoint.bin
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"syscall"
	"time"

	"minigame"
)

type packet struct {
	from netip.AddrPort
	data []byte
}

func main() {
	addr := flag.String("addr", ":40000", "待ち受けるアドレス")
	players := flag.Int("players", 1, "プレイヤーの数")
	interval := flag.Duration("tick", 50*time.Millisecond, "1 tick の長さ")
	dropStale := flag.Bool("drop-stale", false, "重複した入力と古い入力を捨てる（発展B-2）")
	logPath := flag.String("log", "", "終了時に入力の記録を書き出すファイル")
	publish := flag.String("publish", "", "検証役に区間を配る TCP のアドレス（例 :40001。空なら配らない）")
	segment := flag.Uint64("segment", 100, "区間の長さ（tick）")
	cheatAt := flag.Uint64("cheat-at", 0, "この tick の状態で、入力なしに位置を書き換える（0 なら不正をしない）")
	cheatPlayer := flag.Int("cheat-player", 0, "-cheat-at で位置を書き換えるプレイヤー")
	cheatDX := flag.Int("cheat-dx", 5, "-cheat-at で位置に足す量")
	resume := flag.String("resume", "", "検証役のチェックポイントから続きを動かす（発展D）。プレイヤー数もここから決まる")
	flag.Parse()

	// 発展D：引き継ぐ状態。-resume がなければ、ルールで決まる最初の状態（全員 0、tick 0）
	var cp minigame.Checkpoint
	if *resume != "" {
		b, err := os.ReadFile(*resume)
		if err != nil {
			log.Fatal(err)
		}
		if cp, err = minigame.DecodeCheckpoint(b); err != nil {
			log.Fatalf("%s: %v", *resume, err)
		}
		if !cp.Consistent() {
			log.Fatalf("%s: 状態とハッシュチェーンが合いません", *resume)
		}
		*players = len(cp.State.Pos)
		log.Printf("%s から再開します: tick=%d 位置=%v LastSeq=%v H=%x…",
			*resume, cp.State.Tick, cp.State.Pos, cp.LastSeq, cp.Chain[:4])
	}
	if *players < 1 || *players > minigame.MaxPlayers {
		log.Fatalf("-players は 1〜%d", minigame.MaxPlayers)
	}
	if *segment < 1 || *segment > minigame.MaxSegmentTicks {
		log.Fatalf("-segment は 1〜%d", minigame.MaxSegmentTicks)
	}
	if *cheatPlayer < 0 || *cheatPlayer >= *players {
		log.Fatalf("-cheat-player は 0〜%d", *players-1)
	}

	laddr, err := net.ResolveUDPAddr("udp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	conn, err := net.ListenUDP("udp", laddr)
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	log.Printf("待ち受け %v、players=%d、tick=%v、drop-stale=%v", conn.LocalAddr(), *players, *interval, *dropStale)

	var srv *minigame.Server
	var rec *minigame.Recorder
	if *resume != "" {
		srv = minigame.NewServerFrom(cp.State, cp.LastSeq)
		rec = minigame.NewRecorderAt(srv.State, cp.Chain, *segment)
	} else {
		srv = minigame.NewServer(*players)
		rec = minigame.NewRecorder(srv.State, *segment)
	}
	srv.DropStale = *dropStale
	startState := minigame.State{Tick: srv.State.Tick, Pos: append([]int(nil), srv.State.Pos...)}

	// 発展C：各 tick の H を伸ばし、区間を切り出して検証役に配る
	pub := newPublisher(srv.State.Tick, rec.Head())
	if *publish != "" {
		ln, err := net.Listen("tcp", *publish)
		if err != nil {
			log.Fatal(err)
		}
		defer ln.Close()
		go pub.serve(ln)
		log.Printf("検証役への公開 %v、区間 %d tick", ln.Addr(), *segment)
	}

	in := make(chan packet, 1024)
	go readLoop(conn, in)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)

	// owners[p] はプレイヤー p の持ち主のアドレス。最初に Hello を送ってきたアドレスに決める。
	// 署名がないので、IP アドレスを偽装されると防げない（今後の課題）。
	owners := make([]netip.AddrPort, *players)
	var received, rejected int // 受け取った入力の数、捨てたパケットの数（100 tick ごとに数え直す）
	var maxDrift time.Duration

	start := time.Now()
	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
	for {
		select {
		case pk := <-in:
			n, ok := handle(srv, owners, pk)
			received += n
			if !ok {
				rejected++
			}

		case <-ticker.C:
			if *cheatAt > 0 && srv.State.Tick+1 == *cheatAt {
				// 不正：この Step で Tick が cheatAt になる。入力なしに位置を書き換え、Log には何も残さない
				srv.State.Pos[*cheatPlayer] += *cheatDX
				log.Printf("不正: tick %d の状態で、player %d の位置に %d を足しました", *cheatAt, *cheatPlayer, *cheatDX)
			}
			snap := srv.Step()
			h, seg, ok := rec.AfterStep(srv)
			if ok {
				pub.add(h, &seg)
			} else {
				pub.add(h, nil)
			}
			out := minigame.EncodeSnapshot(snap)
			for _, a := range owners {
				if a.IsValid() {
					if _, err := conn.WriteToUDPAddrPort(out, a); err != nil {
						log.Printf("送信 %v: %v", a, err)
					}
				}
			}

			// 実際の経過時間と「Tick × 間隔」のずれ。Ticker は処理が間に合わないと
			// tick を飛ばすので、飛んだぶんだけ、ずれが間隔の倍数で増えていく。
			drift := time.Since(start) - time.Duration(snap.Tick-startState.Tick)*(*interval)
			maxDrift = max(maxDrift, drift)
			if snap.Tick%100 == 0 {
				log.Printf("tick=%d 位置=%v LastSeq=%v 受け取った入力=%d 適用した入力(累計)=%d 捨てたパケット=%d ずれ=%v（最大 %v、飛んだ tick ≒ %d）",
					snap.Tick, snap.Pos, snap.LastSeq, received, len(srv.Log), rejected,
					drift.Round(time.Microsecond), maxDrift.Round(time.Microsecond), drift / *interval)
				received, rejected, maxDrift = 0, 0, 0
			}

		case s := <-sig:
			log.Printf("%v を受け取ったので止めます", s)
			finish(srv, startState, *players, *logPath)
			fmt.Printf("  ハッシュチェーン H[%d]  %x\n", srv.State.Tick, rec.Head())
			return
		}
	}
}

// readLoop はパケットを受け取り続けます。Ping にはその場で Pong を返し
// （tick を待たないので、回線そのものの往復時間が測れる）、それ以外はメインへ渡します。
func readLoop(conn *net.UDPConn, in chan<- packet) {
	buf := make([]byte, 2048)
	for {
		n, from, err := conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			log.Printf("受信: %v", err)
			continue
		}
		data := buf[:n]
		if t, err := minigame.PeekType(data); err == nil && t == minigame.MsgPing {
			if nonce, err := minigame.DecodePing(data); err == nil {
				conn.WriteToUDPAddrPort(minigame.EncodePong(nonce), from)
			}
			continue
		}
		in <- packet{from: from, data: append([]byte(nil), data...)} // buf は使い回すのでコピーする
	}
}

// handle は Hello と Inputs を処理し、受け取った入力の数と、受け入れたかどうかを返します。
// minigame.Server に触るのはメインの goroutine だけなので、mutex は要りません。
func handle(srv *minigame.Server, owners []netip.AddrPort, pk packet) (int, bool) {
	t, err := minigame.PeekType(pk.data)
	if err != nil {
		return 0, false
	}
	switch t {
	case minigame.MsgHello:
		p, err := minigame.DecodeHello(pk.data)
		if err != nil || p >= len(owners) {
			return 0, false
		}
		switch owners[p] {
		case pk.from:
			// Hello の再送。何もしない
		case netip.AddrPort{}:
			owners[p] = pk.from
			log.Printf("player %d = %v", p, pk.from)
		default:
			log.Printf("player %d の Hello を %v から受け取ったが、持ち主は %v", p, pk.from, owners[p])
			return 0, false
		}
		return 0, true

	case minigame.MsgInputs:
		ins, err := minigame.DecodeInputs(pk.data)
		if err != nil {
			return 0, false
		}
		p := ins[0].Player
		if p >= len(owners) || owners[p] != pk.from {
			return 0, false
		}
		for _, x := range ins {
			srv.Receive(x)
		}
		return len(ins), true
	}
	return 0, false // サーバ宛てでない種類
}

// finish は最後の状態を表示し、Log のリプレイが一致するかを確かめ、Log を書き出します。
// -resume のときは、Log は引き継いだ tick からなので、引き継いだ状態からリプレイします。
func finish(srv *minigame.Server, start minigame.State, players int, path string) {
	st := srv.State
	replayed, err := minigame.ReplayFrom(start, srv.Log, st.Tick)
	if err != nil {
		log.Printf("リプレイに失敗: %v", err)
	}
	fmt.Printf("終了: tick=%d 位置=%v LastSeq=%v 適用した入力=%d\n", st.Tick, st.Pos, srv.LastSeq, len(srv.Log))
	fmt.Printf("  本番の状態のハッシュ     %x\n", st.Hash())
	fmt.Printf("  リプレイの状態のハッシュ %x  一致=%v\n", replayed.Hash(), replayed.Hash() == st.Hash())
	if path == "" {
		return
	}
	if start.Tick != 0 {
		// 記録のファイル形式は tick 0 から始まる前提なので、引き継いだときは書き出さない
		log.Printf("-resume で始めたので、記録（tick %d から）は書き出しません", start.Tick)
		return
	}
	if err := os.WriteFile(path, minigame.EncodeLog(players, st.Tick, srv.Log), 0o644); err != nil {
		log.Printf("記録の書き出し: %v", err)
		return
	}
	fmt.Printf("  記録を %s に書き出しました\n", path)
}
