package hid

import (
	"bytes"
	"testing"
)

func TestParseHexRGB(t *testing.T) {
	cases := []struct {
		in      string
		want    RGB
		wantErr bool
	}{
		{in: "#0000ff", want: RGB{0x00, 0x00, 0xFF}},
		{in: "  FFa010 ", want: RGB{0xFF, 0xA0, 0x10}},
		{in: "12345", wantErr: true},
		{in: "1234567", wantErr: true},
		{in: "zzzzzz", wantErr: true},
	}

	for _, tc := range cases {
		got, err := ParseHexRGB(tc.in)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseHexRGB(%q): expected error, got %x", tc.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseHexRGB(%q) unexpected error: %v", tc.in, err)
		}
		if got != tc.want {
			t.Errorf("ParseHexRGB(%q) = %x, want %x", tc.in, got, tc.want)
		}
	}
}

func TestBuildLEDStreamPadding(t *testing.T) {
	mask := []bool{true, false}
	colors := []RGB{
		{0xFF, 0xE0, 0x00},
		{0x00, 0xFF, 0x00},
	}

	stream, err := BuildLEDStream(mask, colors)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stream) != MinLEDStreamBytes {
		t.Fatalf("got length %d, want %d", len(stream), MinLEDStreamBytes)
	}
	// First LED active -> ffe000; second LED off -> 000000; remainder -> 0xff padding.
	if !bytes.Equal(stream[:6], []byte{0xFF, 0xE0, 0x00, 0x00, 0x00, 0x00}) {
		t.Fatalf("unexpected leading stream bytes: %x", stream[:6])
	}
	for i := 6; i < len(stream); i++ {
		if stream[i] != 0xFF {
			t.Fatalf("expected 0xff padding at index %d, got %x", i, stream[i])
		}
	}
}

func TestBuildLEDStreamLengthMismatch(t *testing.T) {
	if _, err := BuildLEDStream([]bool{true}, nil); err == nil {
		t.Fatal("expected error when mask and colors lengths differ")
	}
}

func TestEncodePackets84And124LEDs(t *testing.T) {
	t.Run("84 LEDs (252 bytes)", func(t *testing.T) {
		mask := make([]bool, 84)
		colors := make([]RGB, 84)
		for i := range mask {
			mask[i] = true
			colors[i] = RGB{0x11, 0x22, 0x33}
		}

		stream, err := BuildLEDStream(mask, colors)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// 252 bytes -> pkt0 (44B payload) + 3 full cont (64B each) + 1 tail (16B) = 5 packets.
		packets := EncodePackets(stream)
		if len(packets) != 5 {
			t.Fatalf("got %d packets, want 5", len(packets))
		}
		if !bytes.Equal(packets[0][:Packet0HeaderBytes], packet0Header[:]) {
			t.Fatalf("unexpected packet0 header: %x", packets[0][:Packet0HeaderBytes])
		}
		if len(packets[4]) != 1+16 || packets[4][0] != 0x00 {
			t.Fatalf("unexpected tail packet: len=%d prefix=%x", len(packets[4]), packets[4][0])
		}
	})

	t.Run("124 LEDs (372 bytes)", func(t *testing.T) {
		mask := make([]bool, 124)
		colors := make([]RGB, 124)
		for i := range mask {
			mask[i] = true
			colors[i] = RGB{0x00, 0x00, 0xFF}
		}

		stream, err := BuildLEDStream(mask, colors)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		// 372 bytes -> pkt0 (64B) + 5 full cont (65B each) + 1 tail (9B) = 7 packets.
		packets := EncodePackets(stream)
		if len(packets) != 7 {
			t.Fatalf("got %d packets, want 7", len(packets))
		}
		if len(packets[0]) != HIDPacketSize {
			t.Fatalf("got packet0 size %d, want %d", len(packets[0]), HIDPacketSize)
		}
		for i := 1; i < len(packets)-1; i++ {
			if len(packets[i]) != 1+HIDPacketSize || packets[i][0] != 0x00 {
				t.Fatalf("unexpected continuation packet %d: len=%d prefix=%x", i, len(packets[i]), packets[i][0])
			}
		}
		if packets[6][0] != 0x00 || len(packets[6]) != 1+8 {
			t.Fatalf("unexpected final packet: len=%d prefix=%x", len(packets[6]), packets[6][0])
		}
	})
}
