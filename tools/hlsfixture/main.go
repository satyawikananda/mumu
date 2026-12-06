// Command hlsfixture serves an original synthetic live HLS test pattern on loopback.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

type options struct {
	resolution int
	rate       int
	port       int
	seconds    int
	continuous bool
}

func main() {
	var opts options
	flag.IntVar(&opts.resolution, "resolution", 720, "720 or 1080")
	flag.IntVar(&opts.rate, "rate", 30, "frame rate: 25, 30 or 60")
	flag.IntVar(&opts.port, "port", 18765, "Loopback HTTP port")
	flag.IntVar(&opts.seconds, "seconds", 180, "Fixture duration, 10..3600 seconds")
	flag.BoolVar(&opts.continuous, "continuous-audio", false, "Add a quiet continuous 220 Hz tone to measure audio gaps")
	flag.Parse()
	if err := run(opts); err != nil {
		log.Fatal(err)
	}
}

func run(opts options) error {
	if opts.resolution != 720 && opts.resolution != 1080 {
		return fmt.Errorf("resolution must be 720 or 1080")
	}
	if opts.rate != 25 && opts.rate != 30 && opts.rate != 60 {
		return fmt.Errorf("rate must be 25, 30 or 60")
	}
	if opts.port < 1024 || opts.port > 65535 {
		return fmt.Errorf("port must be 1024..65535")
	}
	if opts.seconds < 10 || opts.seconds > 3600 {
		return fmt.Errorf("seconds must be 10..3600")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, time.Duration(opts.seconds+10)*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("", "mumu-hls-*")
	if err != nil {
		return fmt.Errorf("fixture directory: %w", err)
	}
	defer os.RemoveAll(dir)
	listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(opts.port)))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer listener.Close()
	server := &http.Server{Handler: http.FileServer(http.Dir(dir)), ReadHeaderTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second}
	serverErr := make(chan error, 1)
	go func() { serverErr <- server.Serve(listener) }()
	defer server.Close()
	width := opts.resolution * 16 / 9
	audio := `if(lt(mod(t\,1)\,0.05)\,0.2*sin(2*PI*880*t)\,0)`
	if opts.continuous {
		audio += "+0.02*sin(2*PI*220*t)"
	}
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-hide_banner", "-loglevel", "error", "-re", "-f", "lavfi",
		"-i", fmt.Sprintf("testsrc2=size=%dx%d:rate=%d", width, opts.resolution, opts.rate),
		"-f", "lavfi", "-i", "aevalsrc="+audio+":s=48000",
		"-vf", `drawbox=x=0:y=0:w=160:h=160:color=white:t=fill:enable=lt(mod(t\,1)\,0.05)`,
		"-t", strconv.Itoa(opts.seconds), "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-g", strconv.Itoa(2*opts.rate),
		"-c:a", "aac", "-b:a", "128k", "-f", "hls", "-hls_time", "2", "-hls_list_size", "6",
		"-hls_flags", "delete_segments+omit_endlist+independent_segments", filepath.Join(dir, "index.m3u8"),
	)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start ffmpeg: %w", err)
	}
	processErr := make(chan error, 1)
	go func() { processErr <- cmd.Wait() }()
	log.Printf("original synthetic live HLS: http://127.0.0.1:%d/index.m3u8 (%dp%d); wait for READY", opts.port, opts.resolution, opts.rate)
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	ready := false
	for {
		select {
		case <-ctx.Done():
			<-processErr
			return nil
		case err := <-processErr:
			if err != nil {
				return fmt.Errorf("ffmpeg: %w", err)
			}
			return nil
		case err := <-serverErr:
			cancel()
			<-processErr
			if !errors.Is(err, http.ErrServerClosed) {
				return fmt.Errorf("serve: %w", err)
			}
			return nil
		case <-ticker.C:
			if !ready {
				if _, err := os.Stat(filepath.Join(dir, "index.m3u8")); err == nil {
					log.Print("READY")
					ready = true
				}
			}
		}
	}
}
