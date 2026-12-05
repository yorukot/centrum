package openvpn

import "errors"

var errLZO = errors.New("bad LZO data")

// lzoDecompress decompresses an LZO1X block, as a comp-lzo server may send.
// It follows the stream format the Linux kernel documents in
// Documentation/staging/lzo.rst, checks every bound, and fails on output
// longer than limit.
func lzoDecompress(in []byte, limit int) ([]byte, error) {
	out := make([]byte, 0, min(limit, 4*len(in)+64))
	ip := 0
	next := func() (int, bool) {
		if ip >= len(in) {
			return 0, false
		}
		ip++
		return int(in[ip-1]), true
	}
	// length reads a run length: the bits of the instruction, or, when
	// they are zero, mask plus 255 for every zero byte plus the first
	// non-zero byte.
	length := func(v, mask int) (int, bool) {
		if v&mask != 0 {
			return v & mask, true
		}
		n := mask
		for {
			b, ok := next()
			if !ok {
				return 0, false
			}
			if b != 0 {
				return n + b, true
			}
			n += 255
			if n > limit {
				return 0, false
			}
		}
	}
	literals := func(n int) bool {
		if n > len(in)-ip || len(out)+n > limit {
			return false
		}
		out = append(out, in[ip:ip+n]...)
		ip += n
		return true
	}
	match := func(dist, n int) bool {
		if dist > len(out) || dist <= 0 || len(out)+n > limit {
			return false
		}
		from := len(out) - dist
		for i := range n {
			out = append(out, out[from+i]) // byte by byte: a match may overlap itself
		}
		return true
	}

	state := 0 // literals copied after the last instruction: 0, 1 to 3, or 4 for more
	if len(in) > 0 && in[0] > 17 {
		n := int(in[0]) - 17
		ip = 1
		if !literals(n) {
			return nil, errLZO
		}
		state = min(n, 4)
	}
	for {
		op, ok := next()
		if !ok {
			return nil, errLZO
		}
		var dist, n, extra int
		switch {
		case op < 16 && state == 0:
			// A long literal run.
			l, ok := length(op, 15)
			if !ok || !literals(l+3) {
				return nil, errLZO
			}
			state = 4
			continue
		case op < 16:
			h, ok := next()
			if !ok {
				return nil, errLZO
			}
			n, extra = 2, op&3
			dist = h<<2 + (op>>2)&3 + 1
			if state == 4 {
				n, dist = 3, dist+2048
			}
		case op < 32:
			l, ok := length(op, 7)
			if !ok || ip+2 > len(in) {
				return nil, errLZO
			}
			d := int(in[ip]) | int(in[ip+1])<<8
			ip += 2
			dist = 16384 + (op&8)<<11 + d>>2
			if dist == 16384 {
				// The end of the stream.
				if ip != len(in) {
					return nil, errLZO
				}
				return out, nil
			}
			n, extra = l+2, d&3
		case op < 64:
			l, ok := length(op, 31)
			if !ok || ip+2 > len(in) {
				return nil, errLZO
			}
			d := int(in[ip]) | int(in[ip+1])<<8
			ip += 2
			n, dist, extra = l+2, d>>2+1, d&3
		default:
			h, ok := next()
			if !ok {
				return nil, errLZO
			}
			dist, extra = h<<3+(op>>2)&7+1, op&3
			if op < 128 {
				n = 3 + (op>>5)&1
			} else {
				n = 5 + (op>>5)&3
			}
		}
		if !match(dist, n) || !literals(extra) {
			return nil, errLZO
		}
		state = extra
	}
}
