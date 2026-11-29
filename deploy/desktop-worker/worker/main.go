// Linux desktop lifecycle worker. No API listener, Kubernetes credential or
// workspace mount. The operator must separately authorize access to the socket.
package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

const (
	runtimeDir = "/tmp/ciatto-desktop"
	display    = ":20"
	uid        = 1001
)

func authority(cookie []byte) []byte {
	// Xauthority FamilyWild, display 20, MIT-MAGIC-COOKIE-1.
	b := []byte{255, 255}
	for _, v := range [][]byte{nil, []byte("20"), []byte("MIT-MAGIC-COOKIE-1"), cookie} {
		b = binary.BigEndian.AppendUint16(b, uint16(len(v)))
		b = append(b, v...)
	}
	return b
}

func childEnv(root string) []string {
	return []string{"PATH=/usr/bin:/bin", "HOME=/data", "LANG=C.UTF-8", "DISPLAY=" + display, "XAUTHORITY=" + filepath.Join(root, "Xauthority")}
}

func prepare(root string) error {
	// Never adopt or remove a preexisting directory (including a symlink).
	if err := os.Mkdir(root, 0700); err != nil {
		return err
	}
	cookie := make([]byte, 16)
	if _, err := rand.Read(cookie); err != nil {
		_ = os.Remove(root)
		return err
	}
	f, err := os.OpenFile(filepath.Join(root, "Xauthority"), os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		_ = os.Remove(root)
		return err
	}
	_, err = f.Write(authority(cookie))
	closeErr := f.Close()
	clear(cookie)
	if err != nil || closeErr != nil {
		_ = os.Remove(filepath.Join(root, "Xauthority"))
		_ = os.Remove(root)
		return errors.New("authority write failed")
	}
	return nil
}

func ready(ctx context.Context, root string) error {
	dir, err := os.Lstat(root)
	if err != nil || !dir.IsDir() || dir.Mode().Perm() != 0700 {
		return errors.New("private directory unavailable")
	}
	if st, ok := dir.Sys().(*syscall.Stat_t); !ok || st.Uid != uid {
		return errors.New("private directory owner mismatch")
	}
	for _, p := range []struct {
		name   string
		mode   os.FileMode
		socket bool
	}{{"Xauthority", 0600, false}, {"rfb.sock", 0600, true}} {
		fi, err := os.Lstat(filepath.Join(root, p.name))
		if err != nil || fi.Mode().Perm() != p.mode || p.socket != (fi.Mode()&os.ModeSocket != 0) || (!p.socket && !fi.Mode().IsRegular()) {
			return errors.New("private endpoint unavailable")
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); !ok || st.Uid != uid {
			return errors.New("endpoint owner mismatch")
		}
	}
	c, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "unix", filepath.Join(root, "rfb.sock"))
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	var banner [12]byte
	if _, err = io.ReadFull(c, banner[:]); err != nil {
		return err
	}
	if string(banner[:]) != "RFB 003.008\n" {
		return errors.New("invalid RFB banner")
	}
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, "/usr/bin/xdpyinfo")
	cmd.Env = childEnv(root)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err = cmd.Run(); err != nil {
		return errors.New("X11 unavailable")
	}
	return nil
}

func serve(ctx context.Context) error {
	if os.Getuid() != uid || os.Getgid() != uid {
		return errors.New("unexpected worker identity")
	}
	if err := prepare(runtimeDir); err != nil {
		return errors.New("private runtime directory already exists or is unavailable")
	}
	// This directory was just created by this process on the pod's private tmpfs.
	// Stop and reap the X server before cleanup. No workspace files are touched.
	defer os.RemoveAll(runtimeDir)
	c := exec.Command("/usr/bin/Xvnc", display, "-geometry", "1280x800", "-depth", "24", "-rfbport", "-1", "-rfbunixpath", filepath.Join(runtimeDir, "rfb.sock"), "-rfbunixmode", "0600", "-SecurityTypes", "None", "-nolisten", "tcp", "-auth", filepath.Join(runtimeDir, "Xauthority"), "-SendCutText=0", "-SendPrimary=0", "-AcceptCutText=0")
	c.Env = childEnv(runtimeDir)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Start(); err != nil {
		return errors.New("X server start failed")
	}
	exited := make(chan error, 1)
	go func() { exited <- c.Wait() }()
	stop := func() {
		_ = c.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(4 * time.Second):
			_ = c.Process.Kill()
			<-exited
		}
	}
	timer := time.NewTimer(12 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			stop()
			return nil
		case <-exited:
			return errors.New("X server exited before readiness")
		case <-timer.C:
			stop()
			return errors.New("X server readiness timed out")
		case <-ticker.C:
			if ready(ctx, runtimeDir) == nil {
				fmt.Println("DESKTOP_READY")
				select {
				case <-ctx.Done():
					stop()
					return nil
				case <-exited:
					return errors.New("X server exited unexpectedly")
				}
			}
		}
	}
}

func run() error {
	if len(os.Args) != 2 {
		return errors.New("expected serve or check")
	}
	if os.Getuid() != uid || os.Getgid() != uid {
		return errors.New("unexpected worker identity")
	}
	switch os.Args[1] {
	case "serve":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return serve(ctx)
	case "check":
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if err := ready(ctx, runtimeDir); err != nil {
			return errors.New("desktop not ready")
		}
		fmt.Println("DESKTOP_READY")
		return nil
	default:
		return errors.New("invalid command")
	}
}
func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
