package loreauth

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// protoField is one decoded protobuf field. Bytes is set for length-delimited
// values; Varint for wire types 0 and 1/5's little-endian payload is ignored
// because the UrcAuthApi/RebacApi messages use only varints and strings.
type protoField struct {
	Number int
	Wire   int
	Varint uint64
	Bytes  []byte
}

var errInvalidProto = errors.New("loreauth: invalid protobuf message")

func decodeProto(data []byte) ([]protoField, error) {
	fields := make([]protoField, 0, 4)
	for len(data) > 0 {
		key, n := binary.Uvarint(data)
		if n <= 0 {
			return nil, errInvalidProto
		}
		data = data[n:]
		number := int(key >> 3)
		wire := int(key & 0x7)
		if number <= 0 {
			return nil, errInvalidProto
		}
		field := protoField{Number: number, Wire: wire}
		switch wire {
		case 0:
			value, n := binary.Uvarint(data)
			if n <= 0 {
				return nil, errInvalidProto
			}
			data = data[n:]
			field.Varint = value
		case 1:
			if len(data) < 8 {
				return nil, errInvalidProto
			}
			data = data[8:]
		case 2:
			length, n := binary.Uvarint(data)
			if n <= 0 {
				return nil, errInvalidProto
			}
			data = data[n:]
			if length > uint64(len(data)) {
				return nil, errInvalidProto
			}
			field.Bytes = data[:length]
			data = data[length:]
		case 5:
			if len(data) < 4 {
				return nil, errInvalidProto
			}
			data = data[4:]
		default:
			return nil, fmt.Errorf("%w: unsupported wire type %d", errInvalidProto, wire)
		}
		fields = append(fields, field)
	}
	return fields, nil
}

func protoString(fields []protoField, number int) string {
	for _, field := range fields {
		if field.Number == number && field.Wire == 2 {
			return string(field.Bytes)
		}
	}
	return ""
}

func protoStrings(fields []protoField, number int) []string {
	var values []string
	for _, field := range fields {
		if field.Number == number && field.Wire == 2 {
			values = append(values, string(field.Bytes))
		}
	}
	return values
}

func protoMessage(fields []protoField, number int) ([]protoField, bool, error) {
	for _, field := range fields {
		if field.Number == number && field.Wire == 2 {
			decoded, err := decodeProto(field.Bytes)
			if err != nil {
				return nil, false, err
			}
			return decoded, true, nil
		}
	}
	return nil, false, nil
}

func protoInt32(fields []protoField, number int) (int, bool) {
	for _, field := range fields {
		if field.Number == number && field.Wire == 0 {
			return int(int32(field.Varint)), true
		}
	}
	return 0, false
}

func appendProtoKey(dst []byte, number, wire int) []byte {
	var key [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(key[:], uint64(number)<<3|uint64(wire))
	return append(dst, key[:n]...)
}

func appendProtoVarint(dst []byte, number int, value uint64) []byte {
	dst = appendProtoKey(dst, number, 0)
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], value)
	return append(dst, buf[:n]...)
}

func appendProtoBytes(dst []byte, number int, value []byte) []byte {
	dst = appendProtoKey(dst, number, 2)
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], uint64(len(value)))
	dst = append(dst, buf[:n]...)
	return append(dst, value...)
}

func appendProtoString(dst []byte, number int, value string) []byte {
	return appendProtoBytes(dst, number, []byte(value))
}
