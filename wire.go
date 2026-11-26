package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
)

// The remote and pairing services both use length-prefixed protobuf messages.
// Only varint and byte-string fields are needed for the messages we emit.
func number(tag, value uint64) []byte {
	return binary.AppendUvarint(binary.AppendUvarint(nil, tag<<3), value)
}
func blob(tag uint64, parts ...[]byte) []byte {
	var size int
	for _, part := range parts {
		size += len(part)
	}
	out := binary.AppendUvarint(binary.AppendUvarint(nil, tag<<3|2), uint64(size))
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

type field struct {
	n     uint64
	bytes []byte
}
type message map[uint64]field

func parse(data []byte) (message, error) {
	result := message{}
	for len(data) > 0 {
		key, k := binary.Uvarint(data)
		if k <= 0 || key>>3 == 0 {
			return nil, errors.New("invalid field tag")
		}
		data = data[k:]
		var f field
		var size uint64
		switch key & 7 {
		case 0:
			v, k := binary.Uvarint(data)
			if k <= 0 {
				return nil, errors.New("invalid integer")
			}
			f.n = v
			data = data[k:]
		case 1:
			size = 8
		case 5:
			size = 4
		case 2:
			n, k := binary.Uvarint(data)
			if k <= 0 {
				return nil, errors.New("invalid length")
			}
			size = n
			data = data[k:]
		default:
			return nil, errors.New("unsupported wire type")
		}
		if size > uint64(len(data)) {
			return nil, io.ErrUnexpectedEOF
		}
		f.bytes = data[:size]
		data = data[size:]
		result[key>>3] = f
	}
	return result, nil
}

type channel struct {
	net.Conn
	reader *bufio.Reader
}

func (c *channel) read() (message, error) {
	n, err := binary.ReadUvarint(c.reader)
	if err != nil {
		return nil, err
	}
	if n == 0 || n > 1024*1024 {
		return nil, fmt.Errorf("invalid frame size %d", n)
	}
	data := make([]byte, n)
	if _, err = io.ReadFull(c.reader, data); err != nil {
		return nil, err
	}
	return parse(data)
}
func (c *channel) send(payload []byte) error {
	frame := binary.AppendUvarint(nil, uint64(len(payload)))
	_, err := c.Write(append(frame, payload...))
	return err
}
