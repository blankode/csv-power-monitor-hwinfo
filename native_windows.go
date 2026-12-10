//go:build windows

package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed helper/payload/*
var helperPayload embed.FS

type nativeProcess struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	output *bufio.Scanner
	dir    string
}

// Only the polling goroutine owns this process. No network listener is needed.
var native *nativeProcess
var nextNativeStart time.Time

func unpackHelper(payload []byte, dir string) error {
	z, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		return err
	}
	for _, f := range z.File {
		name := filepath.FromSlash(f.Name)
		if !filepath.IsLocal(name) || strings.Contains(name, ":") || f.Mode()&os.ModeSymlink != 0 {
			return errors.New("Invalid helper archive entry")
		}
		dst := filepath.Join(dir, name)
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0700); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return err
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			r.Close()
			return err
		}
		_, err = io.Copy(out, r)
		r.Close()
		closeErr := out.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return nil
}
func startNative() (*nativeProcess, error) {
	data, err := helperPayload.ReadFile("helper/payload/sensor-helper.zip")
	if err != nil {
		return nil, errors.New("Native sensor helper not bundled; build with build.ps1")
	}
	dir, err := os.MkdirTemp("", "PowerMonitor-sensors-")
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(dir)
		}
	}()
	if err := unpackHelper(data, dir); err != nil {
		return nil, err
	}
	cmd := hiddenCommand(filepath.Join(dir, "SensorHelper.exe"))
	cmd.Dir = dir
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, err
	}
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	ok = true
	return &nativeProcess{cmd: cmd, in: in, output: scanner, dir: dir}, nil
}
func stopNative() {
	if native == nil {
		return
	}
	p := native
	native = nil
	_ = p.in.Close()
	done := make(chan struct{})
	go func() { _ = p.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = p.cmd.Process.Kill()
		<-done
	}
	_ = os.RemoveAll(p.dir)
}
func readNative() ([]Sensor, time.Time, error) {
	if native == nil {
		if time.Now().Before(nextNativeStart) {
			return nil, time.Time{}, errors.New("Waiting to retry integrated sensor reader")
		}
		p, err := startNative()
		if err != nil {
			nextNativeStart = time.Now().Add(10 * time.Second)
			return nil, time.Time{}, err
		}
		native = p
	}
	p := native
	fail := func(err error) ([]Sensor, time.Time, error) {
		stopNative()
		nextNativeStart = time.Now().Add(10 * time.Second)
		return nil, time.Time{}, err
	}
	type result struct {
		data []byte
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		if _, err := io.WriteString(p.in, "read\n"); err != nil {
			ch <- result{err: err}
			return
		}
		if !p.output.Scan() {
			err := p.output.Err()
			if err == nil {
				err = io.EOF
			}
			ch <- result{err: err}
			return
		}
		ch <- result{data: append([]byte(nil), p.output.Bytes()...)}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			return fail(fmt.Errorf("Integrated sensor reader: %w", r.err))
		}
		var status struct{ Error string }
		if err := json.Unmarshal(r.data, &status); err != nil {
			return fail(err)
		}
		if status.Error != "" {
			return fail(errors.New("Integrated sensor reader: " + status.Error))
		}
		ss, err := parseLibre(bytes.NewReader(r.data))
		if err != nil {
			return nil, time.Time{}, err
		}
		return ss, time.Now(), nil
	case <-time.After(15 * time.Second):
		return fail(errors.New("Integrated sensor reader timed out"))
	}
}
