package hid

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	HeaderHex           = "dadbdcdd000000000000000000000000fc0000ff"
	MinLEDStreamBytes   = 252
	HIDPacketSize       = 64
	Packet0PayloadBytes = HIDPacketSize - 20
)

func isHexByte(b byte) bool {
	return (b >= '0' && b <= '9') ||
		(b >= 'a' && b <= 'f') ||
		(b >= 'A' && b <= 'F')
}

// ParseHexRGB converts a 6-character hex string into 3 RGB bytes.
func ParseHexRGB(hexColor string) ([3]byte, error) {
	clean := strings.TrimPrefix(strings.TrimSpace(hexColor), "#")

	// If hexColor is longer than 6 throw error
	if len(clean) != 6 {
		return [3]byte{}, fmt.Errorf("Invvalid 6-digit hex color %q", hexColor)
	}

	// Check chars are not hexbyte
	for i := 0; i < 6; i++ {
		if !isHexByte(clean[i]) {
			return [3]byte{}, fmt.Errorf("Invalid 6-digit hex color %q", hexColor)
		}
	}

	val, err := strconv.ParseUint(clean, 16, 24)
	if err != nil {
		return [3]byte{}, err
	}

	// return the three bytes RGB
	return [3]byte{
		byte((val >> 16) & 0xFF),
		byte((val >> 8) & 0xFF),
		byte(val & 0xFF),
	}, nil
}

// Build LEDS Stream builds the logical LED payload from active flags and resolved RGB colors.
func BuildLEDStream(mask []int, colors [][3]byte) ([]byte, error) {
	if len(mask) != len(colors) {
		return nil, fmt.Errorf("Mask length (%d) does not match colors length (%d)", len(mask), len(colors))
	}

	stream := make([]byte, 0, max(len(mask)*3, MinLEDStreamBytes))
	for i := range mask {
		if mask[i] != 0 {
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

// EncodePackets splits the LED stream into packet0 (64 bytes) and 0x00- prefixed continuation packets.
func EncodePackets(ledStream []byte) ([][]byte, error) {
	header, err := decodeHexFixed(HeaderHex, 20)
	if err != nil {
		return nil, fmt.Errorf("Invalid header: %w", err)
	}

	// Packet 0: 20-byte header + up to 44 bytes of LED stream, zero-padded to 64 bytes.
	pkt0 := make([]byte, HIDPacketSize)
	copy(pkt0[:20], header)
	n0 := min(len(ledStream), Packet0PayloadBytes)
	copy(pkt0[20:20+n0], ledStream[:n0])

	packets := [][]byte{pkt0}
	if len(ledStream) <= Packet0PayloadBytes {
		return packets, nil
	}

	rem := ledStream[Packet0PayloadBytes:]
	for offset := 0; offset < len(rem); offset += HIDPacketSize {
		end := min(offset+HIDPacketSize, len(rem))
		chunk := rem[offset:end]

		// Prefix each continuation chunk with 0x00 (matching '00' + 128 hex chars)
		pkt := make([]byte, 1+len(chunk))
		pkt[0] = 0x00
		copy(pkt[1:], chunk)
		packets = append(packets, pkt)
	}

	return packets, nil
}

func decodeHexFixed(hexStr string, expectedLen int) ([]byte, error) {
	if len(hexStr) != expectedLen*2 {
		return nil, fmt.Errorf("Expected %d hex chars, got %d", expectedLen*2, len(hexStr))
	}
	out := make([]byte, expectedLen)
	for i := 0; i < expectedLen; i++ {
		b, err := strconv.ParseUint(hexStr[i*2:i*2+2], 16, 8)
		if err != nil {
			return nil, err
		}
		out[i] = byte(b)
	}
	return out, nil
}
