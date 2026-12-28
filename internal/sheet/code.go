package sheet

import "errors"

// Code is what the strip of squares at the top of each page says.
type Code struct {
	Form  uint32 // 24 bits of the layout's hash
	Page  int    // from 1 to 15
	Sheet int    // the number of this printed copy, up to 1048575
}

// CodeBits is the length of the strip: 48 bits of content and 16 of check.
const CodeBits = 64

// MaxSheet is the largest copy number the strip can hold.
const MaxSheet = 1<<20 - 1

// Bits lays the code out from left to right.
func (c Code) Bits() [CodeBits]bool {
	v := uint64(c.Form&0xffffff)<<24 | uint64(c.Page&0xf)<<20 | uint64(c.Sheet&MaxSheet)
	v = v<<16 | uint64(crc(v))
	var out [CodeBits]bool
	for i := range out {
		out[i] = v>>(CodeBits-1-i)&1 == 1
	}
	return out
}

// Decode reads the strip, and fails unless the check agrees.
func Decode(bits [CodeBits]bool) (Code, error) {
	var v uint64
	for _, b := range bits {
		v <<= 1
		if b {
			v |= 1
		}
	}
	body := v >> 16
	if crc(body) != uint16(v) {
		return Code{}, errors.New("the code strip does not check out")
	}
	c := Code{Form: uint32(body >> 24), Page: int(body >> 20 & 0xf), Sheet: int(body & MaxSheet)}
	if c.Page == 0 {
		return Code{}, errors.New("the code strip names no page")
	}
	return c, nil
}

// crc is CRC-16/CCITT-FALSE. It starts from 0xffff, so a strip that is all
// white or all black does not pass.
func crc(body uint64) uint16 {
	r := uint16(0xffff)
	for i := 5; i >= 0; i-- {
		r ^= uint16(body>>(8*i)&0xff) << 8
		for range 8 {
			if r&0x8000 != 0 {
				r = r<<1 ^ 0x1021
			} else {
				r <<= 1
			}
		}
	}
	return r
}
