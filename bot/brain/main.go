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
)

const address = "127.0.0.1:7777"

func main() {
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
		handleConn(conn)
	}
}

// handleConn は接続を処理する
func handleConn(conn net.Conn) {
	defer conn.Close()
	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		line := scanner.Text()
		fmt.Println("recv: ", line)
	}

	// Scan()がfalseになったら切断かエラー
	if err := scanner.Err(); err != nil {
		log.Printf("Error reading from connection: %v", err)
	}
	log.Printf("disconnected: %s", conn.RemoteAddr())
}
