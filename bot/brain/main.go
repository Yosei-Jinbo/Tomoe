/*
1. TCP で待ち受ける（例 127.0.0.1:7777）。
2. 接続を1本受け入れる。bot は1体なので同時1接続でよい。 (C側のbotからのメッセージを受け取り, こっちのbrainで判断・行動をする)
3. その接続から1行ずつ読む。
4. 読んだ行を標準出力に表示する。
*/

package main

import (
	"bufio"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"time"
)

const address = "127.0.0.1:7777"

func main() {
	// STATE を時系列で記録するファイル（追記）
	rec, err := os.OpenFile("record.log", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		log.Fatalf("Failed to open record file: %v", err)
	}
	defer rec.Close()

	// 1.TCPで待ち受ける
	listener, err := net.Listen("tcp", address)
	if err != nil {
		log.Fatalf("Failed to listen on %s: %v", address, err)
	}
	defer listener.Close()
	log.Printf("listeining on %s", address)

	// 2.接続を1本受け入れる
	for {
		conn, err := listener.Accept()
		if err != nil {
			log.Printf("Failed to accept connection: %v", err)
			continue
		}
		log.Printf("Accepted connection from %s", conn.RemoteAddr())

		// 3.その接続から1行ずつ読む
		handleConn(conn, rec)
	}
}

// handleConn は接続を処理する
func handleConn(conn net.Conn, rec *os.File) {
	defer conn.Close()
	requested := false // 会社を作ったか（createコマンドをサーバに送ったか?）
	stateCount := 0    // 受け取った STATE の数（チャット間隔用）
	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		line := scanner.Text()
		fmt.Println("recv: ", line)

		// STATE を時系列で記録（将来の F4 リプレイ照合の記録側）
		if strings.HasPrefix(line, "STATE ") {
			fmt.Fprintf(rec, "%s\t%s\n", time.Now().Format(time.RFC3339Nano), line)

			// 周期的にチャット（STATE 5回ごと ≒ 5ゲーム日ごと）
			stateCount++
			if stateCount%5 == 0 {
				msg := fmt.Sprintf("CMD chat hello from bot (%d)\n", stateCount)
				if _, err := conn.Write([]byte(msg)); err != nil {
					log.Printf("write error: %v", err)
					break
				}
				log.Printf("sent: %s", strings.TrimSpace(msg))
			}
		}

		// 会社がなければ, このタイミングで会社を作る
		if !requested && strings.Contains(line, "company=none") {
			if _, err := conn.Write([]byte("CMD create_company\n")); err != nil {
				log.Printf("write error: %v", err)
				break
			}
			requested = true
			log.Println("sent: CMD create_company")
		}
	}

	// Scan()がfalseになったら切断かエラー
	if err := scanner.Err(); err != nil {
		log.Printf("Error reading from connection: %v", err)
	}
	log.Printf("disconnected: %s", conn.RemoteAddr())
}
