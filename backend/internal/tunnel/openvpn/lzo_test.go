package openvpn

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"testing"
)

func TestLZODecompressVectors(t *testing.T) {
	f, err := os.Open("testdata/lzo1x.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	n := 0
	for sc.Scan() {
		if strings.HasPrefix(sc.Text(), "#") {
			continue
		}
		fields := strings.Fields(sc.Text())
		in, _ := hex.DecodeString(fields[0])
		size, _ := strconv.Atoi(fields[1])
		out, err := lzoDecompress(in, 65536)
		if err != nil {
			t.Errorf("vector %d: %v", n, err)
			continue
		}
		sum := sha256.Sum256(out)
		if len(out) != size || hex.EncodeToString(sum[:]) != fields[2] {
			t.Errorf("vector %d: got %d bytes with SHA-256 %x, want %d bytes, %s", n, len(out), sum, size, fields[2])
		}
		// Every truncation fails cleanly.
		for cut := range len(in) {
			if _, err := lzoDecompress(in[:cut], 65536); err == nil {
				t.Errorf("vector %d cut at %d: no error", n, cut)
			}
		}
		n++
	}
	if n < 10 {
		t.Fatalf("read only %d vectors", n)
	}
}

func TestLZODecompressHandMade(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "110000", ""},
		{"first byte literals", "1a" + hex.EncodeToString([]byte("abcdefghi")) + "110000", "abcdefghi"},
		// Three literals, then 0x40-0x7f: copy 3 bytes from 3 back.
		{"short match", "14616263" + "48" + "00" + "110000", "abcabc"},
		// An overlapping match repeats a run: "a", then 7 more from 1 back.
		{"overlap", "1261" + "c0" + "00" + "110000", "aaaaaaaa"},
	}
	for _, tt := range tests {
		in, _ := hex.DecodeString(tt.in)
		out, err := lzoDecompress(in, 1024)
		if err != nil || string(out) != tt.want {
			t.Errorf("%s: got %q, %v; want %q", tt.name, out, err, tt.want)
		}
	}
}

func TestLZODecompressRejects(t *testing.T) {
	tests := map[string]string{
		"no end marker":       "1461626364",
		"match before start":  "1461626364" + "4c" + "ff" + "110000",
		"trailing bytes":      "110000" + "00",
		"output over limit":   "ff" + strings.Repeat("61", 238) + "110000",
		"long run at the end": "00",
		"truncated distance":  "14616263" + "21" + "00",
	}
	for name, s := range tests {
		in, _ := hex.DecodeString(s)
		if out, err := lzoDecompress(in, 100); err == nil {
			t.Errorf("%s: got %q, want an error", name, out)
		}
	}
}
