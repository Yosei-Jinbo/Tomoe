package minigame

import (
	"errors"
	"reflect"
	"testing"
)

// 発展B：書いて読み戻すと、元に戻る
func TestWireRoundTrip(t *testing.T) {
	if p, err := DecodeHello(EncodeHello(7)); err != nil || p != 7 {
		t.Fatalf("Hello: %d, %v", p, err)
	}

	ins := []Input{{Player: 3, Seq: 10, DX: -1}, {Player: 3, Seq: 11, DX: 0}, {Player: 3, Seq: 12, DX: 100}}
	got, err := DecodeInputs(EncodeInputs(3, ins))
	if err != nil || !reflect.DeepEqual(got, ins) {
		t.Fatalf("Inputs: %v, %v", got, err)
	}

	snap := Snapshot{Tick: 1 << 40, Pos: []int{-5, 0, 1 << 40}, LastSeq: []uint32{0, 9, 1<<32 - 1}}
	gotS, err := DecodeSnapshot(EncodeSnapshot(snap))
	if err != nil || !reflect.DeepEqual(gotS, snap) {
		t.Fatalf("Snapshot: %v, %v", gotS, err)
	}

	if n, err := DecodePing(EncodePing(42)); err != nil || n != 42 {
		t.Fatalf("Ping: %d, %v", n, err)
	}
	if n, err := DecodePong(EncodePong(43)); err != nil || n != 43 {
		t.Fatalf("Pong: %d, %v", n, err)
	}
}

// 発展B：並べ方が固定されている（マシンによらず同じバイト列になる）
func TestWireLayoutIsFixed(t *testing.T) {
	got := EncodeSnapshot(Snapshot{Tick: 1, Pos: []int{-1}, LastSeq: []uint32{2}})
	want := []byte{
		1, 3, // version, type
		1, 0, 0, 0, 0, 0, 0, 0, // tick
		1, 0, // n
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, // pos = -1
		2, 0, 0, 0, // lastSeq
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

// 発展B：壊れたバイト列は error になり、panic しない
func TestWireRejectsMalformed(t *testing.T) {
	inputs := EncodeInputs(0, []Input{{Seq: 1, DX: 1}})
	snap := EncodeSnapshot(Snapshot{Tick: 1, Pos: []int{0}, LastSeq: []uint32{0}})

	cases := []struct {
		name string
		b    []byte
		dec  func([]byte) error
	}{
		{"空", nil, decInputs},
		{"version 違い", []byte{2, 2, 0, 0, 1, 1, 0, 0, 0, 1}, decInputs},
		{"未知の type", []byte{1, 9}, decInputs},
		{"type 違い", snap, decInputs},
		{"短い", inputs[:len(inputs)-1], decInputs},
		{"長い", append(append([]byte(nil), inputs...), 0), decInputs},
		{"count 0", []byte{1, 2, 0, 0, 0}, decInputs},
		{"seq 0", []byte{1, 2, 0, 0, 1, 0, 0, 0, 0, 1}, decInputs},
		{"seq が昇順でない", EncodeInputsUnchecked(0, []uint32{5, 5}), decInputs},
		{"player が上限超え", []byte{1, 2, 0xff, 0xff, 1, 1, 0, 0, 0, 1}, decInputs},
		{"Snapshot 短い", snap[:len(snap)-1], decSnapshot},
		{"Snapshot n が上限超え", []byte{1, 3, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff}, decSnapshot},
		{"Ping 短い", []byte{1, 4, 0}, func(b []byte) error { _, err := DecodePing(b); return err }},
	}
	for _, c := range cases {
		if err := c.dec(c.b); !errors.Is(err, ErrMalformed) {
			t.Errorf("%s: err = %v、期待は ErrMalformed", c.name, err)
		}
	}
}

func decInputs(b []byte) error   { _, err := DecodeInputs(b); return err }
func decSnapshot(b []byte) error { _, err := DecodeSnapshot(b); return err }

// EncodeInputsUnchecked は、確かめずに Inputs を組み立てます（改造クライアントの代わり）。
func EncodeInputsUnchecked(player int, seqs []uint32) []byte {
	buf := header(MsgInputs, 3+5*len(seqs))
	buf = le.AppendUint16(buf, uint16(player))
	buf = append(buf, byte(len(seqs)))
	for _, s := range seqs {
		buf = le.AppendUint32(buf, s)
		buf = append(buf, 1)
	}
	return buf
}

// 記録を書いて読み戻すと元に戻り、Replay の前提を破る記録は弾かれる
func TestLogRoundTrip(t *testing.T) {
	r := Run(Config{Players: 2, Delay: 3, Ticks: 30, Predict: true, Reconcile: true, Script: zigzag2})
	log := r.Server.Log
	players, ticks, got, err := DecodeLog(EncodeLog(2, 30, log))
	if err != nil || players != 2 || ticks != 30 || !reflect.DeepEqual(got, log) {
		t.Fatalf("DecodeLog: players=%d ticks=%d err=%v", players, ticks, err)
	}
	if Replay(players, got, ticks).Hash() != r.Server.State.Hash() {
		t.Fatal("読み戻した記録のリプレイが、サーバの状態と一致しない")
	}

	bad := []LoggedInput{{Tick: 5, In: Input{Seq: 1, DX: 1}}, {Tick: 4, In: Input{Seq: 2, DX: 1}}}
	if _, _, _, err := DecodeLog(EncodeLog(1, 10, bad)); !errors.Is(err, ErrMalformed) {
		t.Errorf("Tick が昇順でない記録: err = %v", err)
	}
	late := []LoggedInput{{Tick: 10, In: Input{Seq: 1, DX: 1}}}
	if _, _, _, err := DecodeLog(EncodeLog(1, 10, late)); !errors.Is(err, ErrMalformed) {
		t.Errorf("Tick >= ticks の記録: err = %v", err)
	}
	other := []LoggedInput{{Tick: 0, In: Input{Player: 1, Seq: 1, DX: 1}}}
	if _, _, _, err := DecodeLog(EncodeLog(1, 10, other)); !errors.Is(err, ErrMalformed) {
		t.Errorf("player >= players の記録: err = %v", err)
	}
}

func zigzag2(t uint64, p int) (int, bool) {
	if (t/5)%2 == uint64(p) {
		return +1, true
	}
	return -1, t%3 == 0
}

// どんなバイト列を渡しても panic しない（go test -fuzz=FuzzDecode で探索できる）
func FuzzDecode(f *testing.F) {
	f.Add(EncodeHello(1))
	f.Add(EncodeInputs(0, []Input{{Seq: 1, DX: 1}, {Seq: 2, DX: -1}}))
	f.Add(EncodeSnapshot(Snapshot{Tick: 3, Pos: []int{1, 2}, LastSeq: []uint32{4, 5}}))
	f.Add(EncodePing(9))
	f.Add(EncodeLog(1, 2, []LoggedInput{{Tick: 1, In: Input{Seq: 1, DX: 1}}}))
	f.Add(EncodeSegment(Segment{From: 0, To: 2, Log: []LoggedInput{{Tick: 1, In: Input{Seq: 1, DX: 1}}}}))
	f.Add(EncodeQuery(5))
	f.Add(EncodeAnswer(5, [32]byte{1}, true))
	f.Add(EncodeCheckpoint(NewVerifier(2).Checkpoint()))
	f.Fuzz(func(t *testing.T, b []byte) {
		DecodeHello(b)
		if ins, err := DecodeInputs(b); err == nil {
			// 読めたものは、書き直すと同じバイト列に戻る
			if !reflect.DeepEqual(EncodeInputs(ins[0].Player, ins), b) {
				t.Fatalf("Inputs の書き直しが一致しない: %v", b)
			}
		}
		if s, err := DecodeSnapshot(b); err == nil {
			if !reflect.DeepEqual(EncodeSnapshot(s), b) {
				t.Fatalf("Snapshot の書き直しが一致しない: %v", b)
			}
		}
		DecodePing(b)
		DecodePong(b)
		DecodeLog(b)
		if seg, err := DecodeSegment(b); err == nil {
			if !reflect.DeepEqual(EncodeSegment(seg), b) {
				t.Fatalf("Segment の書き直しが一致しない: %v", b)
			}
		}
		DecodeQuery(b)
		DecodeAnswer(b)
		if cp, err := DecodeCheckpoint(b); err == nil {
			cp.Consistent()
			if !reflect.DeepEqual(EncodeCheckpoint(cp), b) {
				t.Fatalf("Checkpoint の書き直しが一致しない: %v", b)
			}
		}
	})
}
