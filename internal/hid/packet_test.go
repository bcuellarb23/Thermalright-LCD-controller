package hid

import (
	"bytes"
	"testing"
)

func TestParseHexRGB(t *testing.T) {
	rgb, err := ParseHexRGB("#0000ff")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rgb != [3]byte{0x00, 0x00, 0xFF} {
		t.Fatalf("got %x, want 0000ff", rgb)
	}
	if _, err := ParseHexRGB("12345"); err == nil {
		t.Fatalf("Expected error for short hex string")
	}
	if _, err := ParseHexRGB("zzzzzz"); err == nil {
		t.Fatalf("Expected error for non-hex characters")
	}
}

func TestBuildLEDStreamPadding(t *testing.T) {
	mask := []int{1, 0}
	colors := [][3]byte{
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

func TestEncodePackets124LEDs(t *testing.T) {
	mask := make([]int, 124)
	colors := make([][3]byte, 124)
	for i := 0; i < 124; i++ {
		mask[i] = 1
		colors[i] = [3]byte{0x00, 0x00, 0xFF}
	}

	stream, err := BuildLEDStream(mask, colors)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 124 * 3 = 372 bytes -> packet0 (64B) + 5 full continuation packets (65B each) + 1 tail packet (9B).
	packets, err := EncodePackets(stream)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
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
}
