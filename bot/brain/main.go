// docs/bot-brain-design.md の成長ループ版に対応する頭脳.
// 原則: 判断は受け取った観測（ROUTE 行と STATE 行）だけで決まる. 時計も乱数も使わない.
// 待ち時間は frame の差で測る. STATE 1 行につきコマンドは 1 つだけ送る.
package main

import (
	"bufio"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

const address = "127.0.0.1:7777"

// 段階的に有効にするためのスイッチ（設計書「実装の順番」の 2 と 3）
const (
	enableMoreBuses = true // 混んでいる路線への増車（判断 6）
	enableExpand    = true // 新しい町への進出（判断 7）
)

// しきい値（すべて固定の定数. 値は仮で, 実機で調整する）
const (
	minCash     = 20000   // これを下回ったら借りる
	buyCash     = 40000   // 増車してよい資金
	expandCash  = 80000   // 新しい町へ進出してよい資金
	targetCash  = 150000  // これを上回ったら返す
	waitLimit   = 100     // 待ち客がこれを超えたら増車を考える
	busCap      = 6       // 1 路線あたりのバスの上限
	buyCooldown = 74 * 30 // 同じ路線の増車の間隔（フレーム. 約 30 日）
	chatEvery   = 74 * 60 // チャットの間隔（フレーム. 約 60 日）
)

// 観測: ブリッジから届いた 1 回分
type route struct {
	buses   int
	waiting int
	profit  int
}

type state struct {
	frame     int
	company   string
	money     int
	loan      int
	maxLoan   int
	route     int // 最初の路線がそろっているか
	expanding int // 進出の途中か
	townsLeft int
}

// 記憶: 頭脳が持ち越すもの（すべて観測から決まる）
type memory struct {
	createSent bool
	buying     bool        // 増車の途中か
	buyRoute   int         // 増車している路線
	buyTarget  int         // この台数になったら増車完了
	buyWait    bool        // 直前に buy_bus を送ったので, 結果が観測に出るまで 1 回待つ
	lastBuy    map[int]int // 路線ごとの, 最後に増車を決めたフレーム
	lastChat   int
}

// parseFields は "STATE a=1 b=x" を {"a":"1","b":"x"} にする.
func parseFields(line string) map[string]string {
	out := map[string]string{}
	for _, f := range strings.Fields(line)[1:] {
		if k, v, ok := strings.Cut(f, "="); ok {
			out[k] = v
		}
	}
	return out
}

func num(m map[string]string, key string) int {
	n, _ := strconv.Atoi(m[key])
	return n
}

// decide は観測と記憶から, 送るコマンドを 1 つ決める（無ければ ""）.
// 上から順に評価して, 最初に該当したものだけを返す.
func decide(s state, routes []route, mem *memory) string {
	// 0. 会社が無ければ作る（1 回だけ）
	if s.company == "none" {
		if mem.createSent {
			return ""
		}
		mem.createSent = true
		return "CMD create_company"
	}

	// 1. 資金不足なら借りる（借入の上限まで）
	if s.money < minCash && s.loan < s.maxLoan {
		return "CMD loan"
	}

	// 2. 最初の路線（町の中）を作る
	if s.route == 0 {
		return "CMD build_bus_route"
	}

	// 3. 増車の途中なら, 台数が増えるまで続ける
	if mem.buying {
		// 送ったコマンドの結果は次の次の観測に出る. 続けて送ると 1 回多く送ってしまい,
		// 余分なバスを買うので, 1 回おきに送る.
		if mem.buyWait {
			mem.buyWait = false
			return ""
		}
		if mem.buyRoute < len(routes) && routes[mem.buyRoute].buses >= mem.buyTarget {
			mem.buying = false
		} else {
			mem.buyWait = true
			return fmt.Sprintf("CMD buy_bus route=%d", mem.buyRoute)
		}
	}

	// 4. バスが 1 台も無い路線があれば, まず 1 台入れる
	for k, r := range routes {
		if r.buses == 0 {
			mem.buying, mem.buyRoute, mem.buyTarget = true, k, 1
			mem.lastBuy[k] = s.frame
			mem.buyWait = true
			return fmt.Sprintf("CMD buy_bus route=%d", k)
		}
	}

	// 5. 進出の途中なら続ける
	if s.expanding == 1 {
		return "CMD expand"
	}

	// 6. 混んでいる路線に増車する（路線番号の小さい順）
	if enableMoreBuses && s.money > buyCash {
		for k, r := range routes {
			if r.waiting > waitLimit && r.buses < busCap && s.frame-mem.lastBuy[k] >= buyCooldown {
				mem.buying, mem.buyRoute, mem.buyTarget = true, k, r.buses+1
				mem.lastBuy[k] = s.frame
				mem.buyWait = true
				return fmt.Sprintf("CMD buy_bus route=%d", k)
			}
		}
	}

	// 7. 余裕があれば新しい町へ進出する
	if enableExpand && s.townsLeft > 0 && s.money > expandCash {
		return "CMD expand"
	}

	// 7b. 進出先が残っているのに資金が足りなければ, 借りて進出に回す（借入の上限まで）
	if enableExpand && s.townsLeft > 0 && s.loan < s.maxLoan {
		return "CMD loan"
	}

	// 8. 余裕があれば返す
	if s.loan > 0 && s.money > targetCash {
		return "CMD repay"
	}

	// 9. することが無ければ, 一定間隔でチャット
	if s.frame-mem.lastChat >= chatEvery {
		mem.lastChat = s.frame
		return fmt.Sprintf("CMD chat routes=%d money=%d", len(routes), s.money)
	}
	return ""
}

func main() {
	rec, err := os.OpenFile("record.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		log.Fatalf("Failed to open record file: %v", err)
	}
	defer rec.Close()

	listener, err := net.Listen("tcp", address)
	if err != nil {
		log.Fatalf("Failed to listen on %s: %v", address, err)
	}
	defer listener.Close()
	log.Printf("listening on %s", address)

	for {
		conn, err := listener.Accept()
		if err != nil {
			log.Printf("Failed to accept connection: %v", err)
			continue
		}
		log.Printf("Accepted connection from %s", conn.RemoteAddr())
		handleConn(conn, rec)
	}
}

func handleConn(conn net.Conn, rec *os.File) {
	defer conn.Close()
	mem := &memory{lastBuy: map[int]int{}}
	var routes []route // STATE が来るまでに届いた ROUTE 行

	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		line := scanner.Text()
		// 記録の時刻は人が読むためのもの. 判断には使わない.
		fmt.Fprintf(rec, "%s\t%s\n", time.Now().Format(time.RFC3339Nano), line)

		switch {
		case strings.HasPrefix(line, "ROUTE "):
			f := parseFields(line)
			routes = append(routes, route{num(f, "buses"), num(f, "waiting"), num(f, "profit")})

		case strings.HasPrefix(line, "STATE "):
			f := parseFields(line)
			s := state{
				frame: num(f, "frame"), company: f["company"], money: num(f, "money"),
				loan: num(f, "loan"), maxLoan: num(f, "maxloan"), route: num(f, "route"),
				expanding: num(f, "expanding"), townsLeft: num(f, "towns_left"),
			}
			if cmd := decide(s, routes, mem); cmd != "" {
				if _, err := conn.Write([]byte(cmd + "\n")); err != nil {
					log.Printf("write error: %v", err)
					return
				}
				// 送ったコマンドも記録する（再生して照合するときの材料）
				fmt.Fprintf(rec, "%s\t> %s\n", time.Now().Format(time.RFC3339Nano), cmd)
				log.Printf("frame=%d money=%d routes=%d -> %s", s.frame, s.money, len(routes), cmd)
			}
			routes = nil
		}
	}

	if err := scanner.Err(); err != nil {
		log.Printf("Error reading from connection: %v", err)
	}
	log.Printf("disconnected: %s", conn.RemoteAddr())
}
