package indexer

import (
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const (
	scvBool      uint32 = 0
	scvVoid      uint32 = 1
	scvU32       uint32 = 3
	scvI32       uint32 = 4
	scvU64       uint32 = 5
	scvI64       uint32 = 6
	scvTimepoint uint32 = 7
	scvDuration  uint32 = 8
	scvU128      uint32 = 9
	scvI128      uint32 = 10
	scvBytes     uint32 = 13
	scvString    uint32 = 14
	scvSymbol    uint32 = 15
	scvVec       uint32 = 16
	scvMap       uint32 = 17
	scvAddress   uint32 = 18

	scAddrAccount  uint32 = 0
	scAddrContract uint32 = 1

	strKeyVersionAccountID byte = 6 << 3 // 'G'
	strKeyVersionContract  byte = 2 << 3 // 'C'
)

// ScVal represents a decoded Soroban XDR value.
type ScVal struct {
	Type    uint32
	Bool    bool
	U32     uint32
	I32     int32
	U64     uint64
	I64     int64
	I128Hi  int64
	I128Lo  uint64
	Str     string
	Bytes   []byte
	Address string
	Vec     []ScVal
}

// Int64Amount safely converts an SCV_I128 or SCV_I64/SCV_U64 value into int64 stroops.
func (v ScVal) Int64Amount() (int64, error) {
	switch v.Type {
	case scvI128:
		if v.I128Hi == 0 && v.I128Lo <= math.MaxInt64 {
			return int64(v.I128Lo), nil
		}
		if v.I128Hi == -1 && v.I128Lo >= (1<<63) {
			return int64(v.I128Lo), nil
		}
		return 0, fmt.Errorf("i128 value overflows int64: hi=%d lo=%d", v.I128Hi, v.I128Lo)
	case scvI64:
		return v.I64, nil
	case scvU64:
		if v.U64 > math.MaxInt64 {
			return 0, fmt.Errorf("u64 value overflows int64: %d", v.U64)
		}
		return int64(v.U64), nil
	default:
		return 0, fmt.Errorf("unexpected ScVal type %d for amount", v.Type)
	}
}

// DecodeScValBase64 decodes a base64-encoded Soroban XDR ScVal.
func DecodeScValBase64(b64 string) (ScVal, error) {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return ScVal{}, fmt.Errorf("invalid base64: %w", err)
	}
	r := &xdrReader{buf: raw}
	return r.readScVal()
}

type xdrReader struct {
	buf []byte
	pos int
}

func (r *xdrReader) readUint32() (uint32, error) {
	if r.pos+4 > len(r.buf) {
		return 0, errors.New("xdr: unexpected EOF reading uint32")
	}
	v := binary.BigEndian.Uint32(r.buf[r.pos : r.pos+4])
	r.pos += 4
	return v, nil
}

func (r *xdrReader) readUint64() (uint64, error) {
	if r.pos+8 > len(r.buf) {
		return 0, errors.New("xdr: unexpected EOF reading uint64")
	}
	v := binary.BigEndian.Uint64(r.buf[r.pos : r.pos+8])
	r.pos += 8
	return v, nil
}

func (r *xdrReader) readBytesFixed(n int) ([]byte, error) {
	if r.pos+n > len(r.buf) {
		return nil, fmt.Errorf("xdr: unexpected EOF reading %d bytes", n)
	}
	out := make([]byte, n)
	copy(out, r.buf[r.pos:r.pos+n])
	r.pos += n
	if pad := (4 - (n % 4)) % 4; pad > 0 {
		if r.pos+pad > len(r.buf) {
			return nil, errors.New("xdr: unexpected EOF reading padding")
		}
		r.pos += pad
	}
	return out, nil
}

func (r *xdrReader) readOpaque() ([]byte, error) {
	length, err := r.readUint32()
	if err != nil {
		return nil, err
	}
	return r.readBytesFixed(int(length))
}

func (r *xdrReader) readScVal() (ScVal, error) {
	disc, err := r.readUint32()
	if err != nil {
		return ScVal{}, err
	}

	val := ScVal{Type: disc}
	switch disc {
	case scvBool:
		v, err := r.readUint32()
		if err != nil {
			return ScVal{}, err
		}
		val.Bool = v != 0
	case scvVoid:
		// No payload
	case scvU32:
		v, err := r.readUint32()
		if err != nil {
			return ScVal{}, err
		}
		val.U32 = v
	case scvI32:
		v, err := r.readUint32()
		if err != nil {
			return ScVal{}, err
		}
		val.I32 = int32(v)
	case scvU64, scvTimepoint, scvDuration:
		v, err := r.readUint64()
		if err != nil {
			return ScVal{}, err
		}
		val.U64 = v
	case scvI64:
		v, err := r.readUint64()
		if err != nil {
			return ScVal{}, err
		}
		val.I64 = int64(v)
	case scvU128:
		hi, err := r.readUint64()
		if err != nil {
			return ScVal{}, err
		}
		lo, err := r.readUint64()
		if err != nil {
			return ScVal{}, err
		}
		val.I128Hi = int64(hi)
		val.I128Lo = lo
	case scvI128:
		hi, err := r.readUint64()
		if err != nil {
			return ScVal{}, err
		}
		lo, err := r.readUint64()
		if err != nil {
			return ScVal{}, err
		}
		val.I128Hi = int64(hi)
		val.I128Lo = lo
	case scvBytes:
		b, err := r.readOpaque()
		if err != nil {
			return ScVal{}, err
		}
		val.Bytes = b
	case scvString, scvSymbol:
		b, err := r.readOpaque()
		if err != nil {
			return ScVal{}, err
		}
		val.Str = string(b)
	case scvVec:
		present, err := r.readUint32()
		if err != nil {
			return ScVal{}, err
		}
		if present == 1 {
			length, err := r.readUint32()
			if err != nil {
				return ScVal{}, err
			}
			items := make([]ScVal, 0, length)
			for i := uint32(0); i < length; i++ {
				item, err := r.readScVal()
				if err != nil {
					return ScVal{}, err
				}
				items = append(items, item)
			}
			val.Vec = items
		}
	case scvMap:
		present, err := r.readUint32()
		if err != nil {
			return ScVal{}, err
		}
		if present == 1 {
			length, err := r.readUint32()
			if err != nil {
				return ScVal{}, err
			}
			for i := uint32(0); i < length; i++ {
				if _, err := r.readScVal(); err != nil {
					return ScVal{}, err
				}
				if _, err := r.readScVal(); err != nil {
					return ScVal{}, err
				}
			}
		}
	case scvAddress:
		addrType, err := r.readUint32()
		if err != nil {
			return ScVal{}, err
		}
		switch addrType {
		case scAddrAccount:
			pkType, err := r.readUint32()
			if err != nil {
				return ScVal{}, err
			}
			if pkType != 0 {
				return ScVal{}, fmt.Errorf("xdr: unsupported public key type %d", pkType)
			}
			rawKey, err := r.readBytesFixed(32)
			if err != nil {
				return ScVal{}, err
			}
			val.Address = EncodeStrKey(strKeyVersionAccountID, rawKey)
		case scAddrContract:
			rawHash, err := r.readBytesFixed(32)
			if err != nil {
				return ScVal{}, err
			}
			val.Address = EncodeStrKey(strKeyVersionContract, rawHash)
		default:
			return ScVal{}, fmt.Errorf("xdr: unsupported ScAddress type %d", addrType)
		}
	default:
		return ScVal{}, fmt.Errorf("xdr: unsupported ScVal discriminant %d", disc)
	}

	return val, nil
}

// EncodeStrKey encodes a 32-byte Stellar Ed25519 public key or contract hash into StrKey (G... / C...).
func EncodeStrKey(versionByte byte, payload []byte) string {
	buf := make([]byte, 0, 1+len(payload)+2)
	buf = append(buf, versionByte)
	buf = append(buf, payload...)
	crc := crc16XModem(buf)
	buf = append(buf, byte(crc&0xff), byte(crc>>8))
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf)
}

func crc16XModem(data []byte) uint16 {
	var crc uint16
	for _, b := range data {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}
