package main

// A tiny protobuf wire-format reader. The game's telemetry messages are decoded by field number (the schema is
// CIG's, recovered by the community), so Crew Link needs no protobuf library and keeps working if new fields appear.

import (
	"encoding/binary"
	"errors"
	"math"
)

type wireField struct {
	num    int
	typ    int // 0 varint, 1 fixed64, 2 bytes, 5 fixed32
	varint uint64
	bytes  []byte
}

var errTruncated = errors.New("truncated protobuf")

func readVarint(b []byte) (uint64, int, error) {
	var v uint64
	for i := 0; i < len(b) && i < 10; i++ {
		v |= uint64(b[i]&0x7f) << (7 * uint(i))
		if b[i] < 0x80 {
			return v, i + 1, nil
		}
	}
	return 0, 0, errTruncated
}

// eachField calls fn for every field in a message. Unknown wire types stop the walk with an error.
func eachField(b []byte, fn func(f wireField)) error {
	for len(b) > 0 {
		key, n, err := readVarint(b)
		if err != nil {
			return err
		}
		b = b[n:]
		f := wireField{num: int(key >> 3), typ: int(key & 7)}
		switch f.typ {
		case 0:
			v, n, err := readVarint(b)
			if err != nil {
				return err
			}
			f.varint, b = v, b[n:]
		case 1:
			if len(b) < 8 {
				return errTruncated
			}
			f.varint, b = binary.LittleEndian.Uint64(b), b[8:]
		case 2:
			l, n, err := readVarint(b)
			if err != nil || uint64(len(b)-n) < l {
				return errTruncated
			}
			f.bytes, b = b[n:n+int(l)], b[n+int(l):]
		case 5:
			if len(b) < 4 {
				return errTruncated
			}
			f.varint, b = uint64(binary.LittleEndian.Uint32(b)), b[4:]
		default:
			return errors.New("unsupported wire type")
		}
		fn(f)
	}
	return nil
}

func (f wireField) float32() float64 { return float64(math.Float32frombits(uint32(f.varint))) }
func (f wireField) float64() float64 { return math.Float64frombits(f.varint) }
func (f wireField) str() string      { return string(f.bytes) }
func (f wireField) boolean() bool    { return f.varint != 0 }

// packedFloats reads a repeated float field (packed or not).
func (f wireField) floats() []float64 {
	if f.typ == 5 {
		return []float64{f.float32()}
	}
	out := make([]float64, 0, len(f.bytes)/4)
	for i := 0; i+4 <= len(f.bytes); i += 4 {
		out = append(out, float64(math.Float32frombits(binary.LittleEndian.Uint32(f.bytes[i:]))))
	}
	return out
}
