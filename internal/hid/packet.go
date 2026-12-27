package hid

import (
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	// MinLEDStreamBytes is the minimum payload length (84 LEDs * 3 bytes) expected by the controller.
	MinLEDStreamBytes = 252
	// HIDPacketSize is the USB HID report payload size in bytes.
	HIDPacketSize = 64
	// Packet0HeaderBytes is the fixed header size at the start of packet 0.
	Packet0HeaderBytes = 20
	// Packet0PayloadBytes is the number of LED stream bytes carried in packet 0.
	Packet0PayloadBytes = HIDPacketSize - Packet0HeaderBytes
)

// RGB represents a 24-bit R, G, B color triplet.
type RGB [3]byte

var packet0Header = [Packet0HeaderBytes]byte{
	0xda, 0xdb, 0xdc, 0xdd,
	0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00,
	0x00, 0x00, 0x00, 0x00,
	0xfc, 0x00, 0x00, 0xff,
}

// ParseHexRGB converts a 6-character hex string (with optional leading '#') into an RGB triplet.
func ParseHexRGB(hexColor string) (RGB, error) {
	clean := strings.TrimPrefix(strings.TrimSpace(hexColor), "#")
	if len(clean) != 6 {
		return RGB{}, fmt.Errorf("invalid 6-digit hex color %q", hexColor)
	}

	var rgb RGB
	if _, err := hex.Decode(rgb[:], []byte(clean)); err != nil {
		return RGB{}, fmt.Errorf("invalid 6-digit hex color %q: %w", hexColor, err)
	}
	return rgb, nil
}

// BuildLEDStream builds the logical LED payload from active flags and resolved RGB colors.
// Inactive LEDs emit 0x000000; streams shorter than MinLEDStreamBytes are padded with 0xFF.
func BuildLEDStream(mask []bool, colors []RGB) ([]byte, error) {
	if len(mask) != len(colors) {
		return nil, fmt.Errorf("mask length (%d) does not match colors length (%d)", len(mask), len(colors))
	}

	stream := make([]byte, 0, max(len(mask)*3, MinLEDStreamBytes))
	for i, on := range mask {
		if on {
			stream = append(stream, colors[i][0], colors[i][1], colors[i][2])
		} else {
			stream = append(stream, 0x00, 0x00, 0x00)
		}
	}

	for len(stream) < MinLEDStreamBytes {
		stream = append(stream, 0xFF)
	}
	return stream, nil
}

// EncodePackets splits an LED stream into packet 0 (64 bytes) and 0x00-prefixed continuation packets.
func EncodePackets(ledStream []byte) [][]byte {
	pkt0 := make([]byte, HIDPacketSize)
	copy(pkt0[:Packet0HeaderBytes], packet0Header[:])
	n0 := min(len(ledStream), Packet0PayloadBytes)
	copy(pkt0[Packet0HeaderBytes:Packet0HeaderBytes+n0], ledStream[:n0])

	if len(ledStream) <= Packet0PayloadBytes {
		return [][]byte{pkt0}
	}

	rem := ledStream[Packet0PayloadBytes:]
	numCont := (len(rem) + HIDPacketSize - 1) / HIDPacketSize
	packets := make([][]byte, 1, 1+numCont)
	packets[0] = pkt0

	for offset := 0; offset < len(rem); offset += HIDPacketSize {
		end := min(offset+HIDPacketSize, len(rem))
		chunk := rem[offset:end]

		// Prefix each continuation chunk with report ID 0x00.
		pkt := make([]byte, 1+len(chunk))
		pkt[0] = 0x00
		copy(pkt[1:], chunk)
		packets = append(packets, pkt)
	}
	return packets
}
