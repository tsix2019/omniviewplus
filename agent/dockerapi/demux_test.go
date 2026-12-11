package dockerapi

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"testing"
)

func frame(stream byte, data string) []byte {
	hdr := [8]byte{stream}
	binary.BigEndian.PutUint32(hdr[4:], uint32(len(data)))
	return append(hdr[:], data...)
}

func TestDemuxMergesStreams(t *testing.T) {
	var in bytes.Buffer
	in.Write(frame(1, "hello\n"))
	in.Write(frame(2, "oops\n"))
	in.Write(frame(1, "")) // zero-length frames are legal
	in.Write(frame(1, "world\n"))
	d := &demuxReader{br: bufio.NewReader(&in)}
	got, err := io.ReadAll(d)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hello\noops\nworld\n" {
		t.Fatalf("got %q", got)
	}
}

func TestDemuxSmallReadsAndLargeFrames(t *testing.T) {
	big := bytes.Repeat([]byte("x"), 100000)
	var in bytes.Buffer
	in.Write(frame(1, string(big)))
	in.Write(frame(2, "tail"))
	d := &demuxReader{br: bufio.NewReaderSize(&in, 16)}
	var out bytes.Buffer
	buf := make([]byte, 7)
	for {
		n, err := d.Read(buf)
		out.Write(buf[:n])
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if out.Len() != 100004 || !bytes.HasSuffix(out.Bytes(), []byte("xtail")) {
		t.Fatalf("len=%d suffix=%q", out.Len(), out.Bytes()[out.Len()-5:])
	}
}

func TestDemuxTruncatedHeaderIsEOF(t *testing.T) {
	in := bytes.NewBuffer(append(frame(1, "ok"), 1, 0, 0)) // stream cut inside a header
	d := &demuxReader{br: bufio.NewReader(in)}
	got, err := io.ReadAll(d)
	if err != nil || string(got) != "ok" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestDemuxTruncatedPayloadIsUnexpectedEOF(t *testing.T) {
	full := frame(1, "hello world")
	d := &demuxReader{br: bufio.NewReader(bytes.NewReader(full[:8+5]))} // header + 5 of 11 bytes
	got, err := io.ReadAll(d)
	if err != io.ErrUnexpectedEOF || string(got) != "hello" {
		t.Fatalf("got %q, %v", got, err)
	}
}
