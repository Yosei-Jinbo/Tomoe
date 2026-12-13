package main

import (
	"bufio"
	"log"
	"net"
	"sync"

	"minigame"
)

// publisher は、区間と各 tick の H を貯めておき、TCP でつないできた検証役に配ります（発展C）。
//
//   - 接続した検証役には、tick 0 からの区間をすべて順に送り、そのあとは新しい区間ができるたびに送る。
//     途中から起動した検証役や、起動し直した検証役も、最初から確かめられる。
//   - 検証役からの Query（H[t] を教えて）には Answer を返す。二分探索に使う。
//
// メインの goroutine が add で書き込み、接続ごとの goroutine が読むので、mutex で守ります。
type publisher struct {
	mu     sync.Mutex
	base   uint64        // chain[0] の tick（-resume なら引き継いだ tick、そうでなければ 0）
	chain  [][32]byte    // chain[i] = H[base+i]
	segs   [][]byte      // EncodeSegment 済みの区間
	notify chan struct{} // 新しい区間ができたら close して作り直す
}

func newPublisher(base uint64, head [32]byte) *publisher {
	return &publisher{base: base, chain: [][32]byte{head}, notify: make(chan struct{})}
}

// add は Step のたびに呼びます。seg が nil でなければ区間も貯めて、待っている接続を起こします。
func (p *publisher) add(h [32]byte, seg *minigame.Segment) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.chain = append(p.chain, h)
	if seg != nil {
		p.segs = append(p.segs, minigame.EncodeSegment(*seg))
		close(p.notify)
		p.notify = make(chan struct{})
	}
}

func (p *publisher) at(t uint64) ([32]byte, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if t < p.base || t-p.base >= uint64(len(p.chain)) {
		return [32]byte{}, false
	}
	return p.chain[t-p.base], true
}

func (p *publisher) serve(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go p.handle(conn)
	}
}

func (p *publisher) handle(conn net.Conn) {
	defer conn.Close()
	log.Printf("検証役が接続しました: %v", conn.RemoteAddr())
	defer log.Printf("検証役との接続を閉じました: %v", conn.RemoteAddr())

	// 読む側：Query を受け取ってチャネルへ渡す
	done := make(chan struct{})
	defer close(done)
	queries := make(chan uint64)
	go func() {
		defer close(queries)
		r := bufio.NewReader(conn)
		for {
			b, err := minigame.ReadFrame(r)
			if err != nil {
				return
			}
			t, err := minigame.DecodeQuery(b)
			if err != nil {
				log.Printf("検証役 %v から不正なメッセージ: %v", conn.RemoteAddr(), err)
				return
			}
			select {
			case queries <- t:
			case <-done:
				return
			}
		}
	}()

	// 書く側：この goroutine だけが conn に書く
	w := bufio.NewWriter(conn)
	write := func(msg []byte) bool {
		return minigame.WriteFrame(w, msg) == nil && w.Flush() == nil
	}
	next := 0
	for {
		p.mu.Lock()
		var frame []byte
		if next < len(p.segs) {
			frame = p.segs[next]
			next++
		}
		wait := p.notify
		p.mu.Unlock()

		if frame != nil {
			if !write(frame) {
				return
			}
			continue
		}
		select {
		case <-wait:
		case t, ok := <-queries:
			if !ok {
				return
			}
			h, known := p.at(t)
			if !write(minigame.EncodeAnswer(t, h, known)) {
				return
			}
		}
	}
}
