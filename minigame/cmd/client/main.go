// Command client は minigame のクライアントを UDP で動かします（発展B）。
//
//	go run ./cmd/client -server 192.168.0.13:40000 -predict -reconcile
//
// 一定の間隔（-tick）ごとに、筋書き（-script）どおりの操作を送り、
// 届いた Snapshot を反映して、画面の位置を記録します。
//
// 発展D：-server にカンマ区切りで予備のサーバを並べると、Snapshot が -failover の時間
// 届かなかったときに次のサーバへ切り替えます。-recover を指定すると、処理済みの入力を覚えておき、
// 新しいサーバが巻き戻っていたら送り直します。
//
//	go run ./cmd/client -server 192.168.0.13:40000,192.168.0.14:40000 \
//	    -predict -reconcile -drop-stale -resend 32 -recover 400
package main

import (
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"minigame"
)

// scripts は「tick t に何を操作するか」です。ok=false なら操作なし。
var scripts = map[string]func(t uint64) (dx int, ok bool){
	// テストと同じ。最初の 10 tick だけ右へ動く
	"right10": func(t uint64) (int, bool) { return +1, t < 10 },
	// 20 tick 右、20 tick 左、を繰り返す
	"zigzag": func(t uint64) (int, bool) {
		if t/20%2 == 0 {
			return +1, true
		}
		return -1, true
	},
	// ずっと右へ動く（サーバの交代で巻き戻った分が、位置の差として見える）
	"right": func(t uint64) (int, bool) { return +1, true },
	// 何もしない（往復時間を測るだけ）
	"idle": func(t uint64) (int, bool) { return 0, false },
}

// received は届いた Snapshot と、受け取った時刻（start からの経過）です。
// gen は、どの接続で受け取ったか（サーバを切り替えるたびに 1 増える）。
type received struct {
	s   minigame.Snapshot
	at  time.Duration
	gen int
}

type pong struct {
	rtt time.Duration
}

func main() {
	server := flag.String("server", "127.0.0.1:40000", "サーバのアドレス。カンマで区切ると予備のサーバ（発展D）")
	player := flag.Int("player", 0, "自分のプレイヤー番号")
	interval := flag.Duration("tick", 50*time.Millisecond, "1 tick の長さ")
	predict := flag.Bool("predict", false, "サーバの返事を待たずに画面を動かす")
	reconcile := flag.Bool("reconcile", false, "Snapshot が来たら、未処理の入力をやり直す")
	dropStale := flag.Bool("drop-stale", false, "古い Snapshot を無視する（発展B-2）")
	resend := flag.Int("resend", 1, "1つのパケットに入れる入力の数。2 以上なら未処理の入力を再送する（-reconcile と、サーバの -drop-stale が必要）")
	failover := flag.Duration("failover", time.Second, "Snapshot がこの時間届かなければ、次のサーバへ切り替える（サーバが2つ以上のとき）")
	recoverN := flag.Int("recover", 0, "処理済みの入力を新しいほうからこの数だけ覚え、巻き戻ったサーバに送り直す（発展D。-resend 2 以上が必要）")
	scriptName := flag.String("script", "right10", "操作の筋書き: right10, zigzag, right, idle")
	ticks := flag.Uint64("ticks", 200, "動かす tick の数（0 なら Ctrl+C まで）")
	pingEvery := flag.Duration("ping", 200*time.Millisecond, "Ping を送る間隔")
	csvPath := flag.String("csv", "", "1 tick ごとの記録を書き出す CSV ファイル")
	flag.Parse()

	script, ok := scripts[*scriptName]
	if !ok {
		log.Fatalf("-script %q はありません", *scriptName)
	}
	if *player < 0 || *player >= minigame.MaxPlayers {
		log.Fatalf("-player は 0〜%d", minigame.MaxPlayers-1)
	}
	if *resend < 1 || *resend > minigame.MaxBatch {
		log.Fatalf("-resend は 1〜%d", minigame.MaxBatch)
	}
	if *resend > 1 && !*reconcile {
		log.Fatal("-resend 2 以上には -reconcile が必要（未処理の入力を pending から取り出すため）")
	}
	if *recoverN < 0 || (*recoverN > 0 && *resend < 2) {
		log.Fatal("-recover には -resend 2 以上が必要（戻した入力は再送で届けるため）")
	}

	var servers []*net.UDPAddr
	for _, s := range strings.Split(*server, ",") {
		a, err := net.ResolveUDPAddr("udp", strings.TrimSpace(s))
		if err != nil {
			log.Fatal(err)
		}
		servers = append(servers, a)
	}

	var rec *csv.Writer
	if *csvPath != "" {
		f, err := os.Create(*csvPath)
		if err != nil {
			log.Fatal(err)
		}
		defer f.Close()
		rec = csv.NewWriter(f)
		defer rec.Flush()
		rec.Write([]string{"ms", "tick", "server", "sent_seq", "shown", "srv_tick", "srv_pos", "last_seq", "pending"})
	}

	start := time.Now()
	snaps := make(chan received, 256)
	pongs := make(chan pong, 64)

	// サーバを切り替えても、自分のアドレス（ポート）は変えない。前のサーバに戻ったとき、
	// サーバの持ち主の表（最初に Hello を送ってきたアドレス）と食い違わないようにするため。
	var local *net.UDPAddr
	gen := 0
	dial := func(i int) *net.UDPConn {
		gen++
		conn, err := net.DialUDP("udp", local, servers[i])
		if err != nil {
			log.Fatal(err)
		}
		local = conn.LocalAddr().(*net.UDPAddr)
		go readLoop(conn, gen, start, *player, snaps, pongs)
		return conn
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)

	// 1. Hello を送り、最初の Snapshot が届くまで待つ。届かなければ次のサーバを試す
	cur := 0
	var conn *net.UDPConn
	var first minigame.Snapshot
	for {
		conn = dial(cur)
		var err error
		if first, err = join(conn, gen, *player, snaps, sig); err == nil {
			break
		}
		log.Printf("%v: %v", servers[cur], err)
		conn.Close()
		if cur++; cur == len(servers) {
			log.Fatal("どのサーバにもつながりません")
		}
	}
	defer func() { conn.Close() }()
	log.Printf("参加しました: %v、player=%d、サーバの tick=%d", servers[cur], *player, first.Tick)

	c := &minigame.Client{ID: *player, Predict: *predict, Reconcile: *reconcile, DropStale: *dropStale, KeepAcked: *recoverN}
	c.OnSnapshot(first)

	var (
		latest     = first                      // 最後に受け取った（反映したとは限らない）Snapshot
		sentAt     = map[uint32]time.Duration{} // 入力を送った時刻
		acked      uint32                       // サーバが処理済みと返してきた最大の Seq
		rtts       []time.Duration              // Ping の往復時間
		ackDelays  []time.Duration              // 入力を送ってから、LastSeq に反映されるまで
		gotSnaps   = 1                          // 受け取った Snapshot の数
		ignored    int                          // 古いので無視した Snapshot の数
		lastPing   time.Duration
		sent       uint32
		lastSnapAt = time.Since(start) // 今のサーバから最後に Snapshot を受け取った時刻
		joining    bool                // サーバを切り替えて、まだ Snapshot が届いていない
		switches   int
	)

	ticker := time.NewTicker(*interval)
	defer ticker.Stop()
loop:
	for t := uint64(0); *ticks == 0 || t < *ticks; t++ {
		select {
		case <-ticker.C:
		case <-sig:
			break loop
		}
		now := time.Since(start)

		// 1'. （発展D）Snapshot がしばらく届かなければ、次のサーバへ切り替える
		if len(servers) > 1 && now-lastSnapAt > *failover {
			conn.Close()
			cur = (cur + 1) % len(servers)
			conn = dial(cur)
			c.ResetServer()
			joining, lastSnapAt = true, now
			switches++
			fmt.Printf("\n%v に切り替えます（Snapshot が %v 届かないため）\n", servers[cur], *failover)
		}
		if joining {
			conn.Write(minigame.EncodeHello(*player)) // 新しいサーバの持ち主の表に載るまで送り続ける
		}

		// 2. 操作を送る
		var batch []minigame.Input
		var sentSeq uint32
		if dx, ok := script(t); ok {
			in := c.MakeInput(dx)
			sentAt[in.Seq] = now
			sentSeq, sent = in.Seq, in.Seq
			batch = []minigame.Input{in}
		}
		if *resend > 1 {
			// 新しい操作がない tick でも、未処理の入力が残っていれば送り直す
			batch = c.Unacked(*resend)
		}
		// 切り替えたあとは、最初の Snapshot で新しいサーバの LastSeq を知るまで送らない。
		// 先に送ると、新しいサーバが新しい入力を先に適用して LastSeq が進み、
		// あとで送り直す巻き戻った入力（それより小さい Seq）が捨てられてしまう。
		if len(batch) > 0 && !joining {
			if _, err := conn.Write(minigame.EncodeInputs(*player, batch)); err != nil {
				log.Printf("送信: %v", err)
			}
		}

		// 3. 届いている Snapshot を、届いた順にすべて反映する
	drain:
		for {
			select {
			case r := <-snaps:
				if r.gen != gen {
					continue // 切り替える前のサーバのもの
				}
				s := r.s
				gotSnaps++
				latest = s
				lastSnapAt = r.at
				if joining {
					joining = false
					fmt.Printf("\n%v に参加しました: サーバの tick=%d 位置=%d LastSeq=%d（自分が送った最後は %d）\n",
						servers[cur], s.Tick, s.Pos[*player], s.LastSeq[*player], sent)
				}
				if !c.OnSnapshot(s) {
					ignored++
				}
				if last := s.LastSeq[*player]; last > acked {
					for seq := acked + 1; seq <= last; seq++ {
						if at, ok := sentAt[seq]; ok {
							ackDelays = append(ackDelays, r.at-at)
							delete(sentAt, seq)
						}
					}
					acked = last
				}
			default:
				break drain
			}
		}

		// 4. Ping を送り、届いている Pong を集める
		if now-lastPing >= *pingEvery {
			conn.Write(minigame.EncodePing(uint64(time.Since(start))))
			lastPing = now
		}
	pongs:
		for {
			select {
			case p := <-pongs:
				rtts = append(rtts, p.rtt)
			default:
				break pongs
			}
		}

		// 5. 記録する
		srvPos := latest.Pos[*player]
		fmt.Printf("\rtick=%-5d 画面=%-5d サーバ=%-5d (tick %-5d) pending=%-4d 送った=%-5d 処理済み=%-5d",
			t, c.Pos, srvPos, latest.Tick, c.Pending(), sent, latest.LastSeq[*player])
		if rec != nil {
			rec.Write([]string{
				strconv.FormatInt(now.Milliseconds(), 10),
				strconv.FormatUint(t, 10),
				strconv.Itoa(cur),
				strconv.FormatUint(uint64(sentSeq), 10),
				strconv.Itoa(c.Pos),
				strconv.FormatUint(latest.Tick, 10),
				strconv.Itoa(srvPos),
				strconv.FormatUint(uint64(latest.LastSeq[*player]), 10),
				strconv.Itoa(c.Pending()),
			})
		}
	}
	fmt.Println()

	fmt.Printf("Ping の往復時間       %s\n", summary(rtts))
	fmt.Printf("入力が処理されるまで  %s\n", summary(ackDelays))
	fmt.Printf("送った入力=%d 処理済みと返ってきた=%d 返事のないまま=%d\n", sent, acked, len(sentAt))
	if switches == 0 {
		span := latest.Tick - first.Tick + 1
		fmt.Printf("Snapshot: 受け取った=%d（届くはずの数 %d）古いので無視した=%d\n", gotSnaps, span, ignored)
	} else {
		fmt.Printf("Snapshot: 受け取った=%d 古いので無視した=%d、サーバの切り替え=%d 回\n", gotSnaps, ignored, switches)
	}
	fmt.Printf("最後: 画面=%d サーバ=%d（tick %d）\n", c.Pos, latest.Pos[*player], latest.Tick)
}

// join は Hello を送り、接続 gen で最初の Snapshot が届くのを待ちます。
func join(conn *net.UDPConn, gen, player int, snaps <-chan received, sig <-chan os.Signal) (minigame.Snapshot, error) {
	retry := time.NewTicker(100 * time.Millisecond)
	defer retry.Stop()
	timeout := time.After(5 * time.Second)
	for {
		conn.Write(minigame.EncodeHello(player))
		select {
		case r := <-snaps:
			if r.gen == gen {
				return r.s, nil
			}
		case <-retry.C:
		case <-timeout:
			return minigame.Snapshot{}, errors.New("5 秒待ってもサーバから Snapshot が届きません")
		case <-sig:
			return minigame.Snapshot{}, errors.New("中断しました")
		}
	}
}

// readLoop はサーバからのパケットを受け取り続けます。conn を閉じると終わります。
// 自分の位置が入っていない Snapshot（n が小さすぎる）は捨てます。
func readLoop(conn *net.UDPConn, gen int, start time.Time, player int, snaps chan<- received, pongs chan<- pong) {
	buf := make([]byte, 2048)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			// サーバが止まっていると、ICMP を受けて "connection refused" になる
			continue
		}
		data := buf[:n]
		t, err := minigame.PeekType(data)
		if err != nil {
			continue
		}
		switch t {
		case minigame.MsgSnapshot:
			s, err := minigame.DecodeSnapshot(data)
			if err != nil || len(s.Pos) <= player {
				continue
			}
			select {
			case snaps <- received{s: s, at: time.Since(start), gen: gen}:
			default: // メインが追いつかないときは捨てる（Snapshot は毎回全体なので困らない）
			}
		case minigame.MsgPong:
			nonce, err := minigame.DecodePong(data)
			if err != nil {
				continue
			}
			// 受け取った時点で測る（メインのループの待ちを含めない）
			rtt := time.Since(start) - time.Duration(nonce)
			if rtt < 0 {
				continue // 送っていない時刻。でたらめな Pong
			}
			select {
			case pongs <- pong{rtt: rtt}:
			default:
			}
		}
	}
}

// summary は時間の列を「最小 / 中央 / 99% / 最大」にまとめます。
func summary(ds []time.Duration) string {
	if len(ds) == 0 {
		return "（なし）"
	}
	s := slices.Clone(ds)
	slices.Sort(s)
	q := func(f float64) time.Duration { return s[int(f*float64(len(s)-1))].Round(time.Microsecond) }
	return fmt.Sprintf("最小 %v / 中央 %v / 99%% %v / 最大 %v（%d 回）", q(0), q(0.5), q(0.99), q(1), len(s))
}
