package mieru

import (
	"errors"
	"io"
	"net"
)

type countingWriter struct {
	io.Writer
	add func(int64)
}

func (w countingWriter) Write(p []byte) (int, error) {
	n, err := w.Writer.Write(p)
	w.add(int64(n))
	return n, err
}

func relayTCP(client, downstream net.Conn, counter *SessionCounter) error {
	errorsCh := make(chan error, 2)
	go func() {
		_, err := io.Copy(countingWriter{Writer: downstream, add: counter.AddUpload}, client)
		errorsCh <- err
	}()
	go func() {
		_, err := io.Copy(countingWriter{Writer: client, add: counter.AddDownload}, downstream)
		errorsCh <- err
	}()

	first := <-errorsCh
	_ = client.Close()
	_ = downstream.Close()
	second := <-errorsCh
	if isExpectedClose(first) && isExpectedClose(second) {
		return nil
	}
	if !isExpectedClose(first) {
		return first
	}
	return second
}

func isExpectedClose(err error) bool {
	return err == nil || errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed)
}
