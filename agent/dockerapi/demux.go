package dockerapi

import (
	"bufio"
	"encoding/binary"
	"io"
)

// demuxReader strips Docker's 8-byte multiplexing headers
// ({STREAM_TYPE, 0, 0, 0, SIZE1..SIZE4}, size big-endian) and yields the
// payload of stdout and stderr frames in arrival order.
type demuxReader struct {
	br     *bufio.Reader
	remain uint32 // payload bytes left in the current frame
}

func (d *demuxReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	for d.remain == 0 {
		var hdr [8]byte
		if _, err := io.ReadFull(d.br, hdr[:]); err != nil {
			if err == io.ErrUnexpectedEOF {
				err = io.EOF
			}
			return 0, err
		}
		d.remain = binary.BigEndian.Uint32(hdr[4:])
	}
	if uint32(len(p)) > d.remain {
		p = p[:d.remain]
	}
	n, err := d.br.Read(p)
	d.remain -= uint32(n)
	if err == io.EOF && d.remain > 0 {
		err = io.ErrUnexpectedEOF // the payload was cut mid-frame
	}
	return n, err
}

// demuxBody couples the demultiplexer with the response body's Close.
type demuxBody struct {
	demuxReader
	body io.Closer
}

func (b *demuxBody) Close() error { return b.body.Close() }
