// Package voice runs an external full-duplex voice model (PersonaPlex via
// personaplex-mlx's local mode) as a child process. The child owns the
// microphone and speakers; leetbub only supplies the prompt and reads the
// model's spoken text from stdout.
package voice

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

type EventKind int

const (
	EventReady EventKind = iota // model loaded, audio streaming
	EventText                   // a piece of what the model is saying
	EventExit                   // process ended; Err is set unless stopped
)

type Event struct {
	Kind EventKind
	Text string
	Err  error
}

type Session struct {
	cmd     *exec.Cmd
	events  chan Event
	stopped chan struct{}
	once    sync.Once

	mu     sync.Mutex
	stderr []string // last lines, for error reports
}

// Start launches argv plus --voice and --text-prompt. stdout must not be a
// TTY so personaplex-mlx prints raw text tokens.
func Start(argv []string, voiceName, prompt string) (*Session, error) {
	if len(argv) == 0 {
		return nil, errors.New("voice command is empty")
	}
	args := append(append([]string(nil), argv[1:]...), "--voice", voiceName, "--text-prompt", prompt)
	cmd := exec.Command(argv[0], args...)
	// Own process group so Stop reaches the multiprocessing children too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s := &Session{cmd: cmd, events: make(chan Event, 256), stopped: make(chan struct{})}

	var wg sync.WaitGroup
	wg.Go(func() { s.readText(stdout) })
	wg.Go(func() { s.readLogs(stderr) })
	go func() {
		wg.Wait()
		err := cmd.Wait()
		select {
		case <-s.stopped:
			err = nil
		default:
			if err == nil {
				err = errors.New("voice process exited")
			}
			err = fmt.Errorf("%w%s", err, s.tail())
		}
		s.events <- Event{Kind: EventExit, Err: err}
		close(s.events)
	}()
	return s, nil
}

func (s *Session) Events() <-chan Event { return s.events }

func (s *Session) readText(r io.Reader) {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			s.events <- Event{Kind: EventText, Text: string(buf[:n])}
		}
		if err != nil {
			return
		}
	}
}

func (s *Session) readLogs(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		s.mu.Lock()
		s.stderr = append(s.stderr, line)
		if len(s.stderr) > 8 {
			s.stderr = s.stderr[1:]
		}
		s.mu.Unlock()
		// The client starts streaming audio right after this handshake.
		if strings.Contains(line, "[CLIENT] received") {
			s.events <- Event{Kind: EventReady}
		}
	}
}

func (s *Session) tail() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.stderr) == 0 {
		return ""
	}
	return ": " + strings.Join(s.stderr[max(0, len(s.stderr)-3):], " | ")
}

// Stop interrupts the process group (personaplex-mlx exits cleanly on
// SIGINT) and kills it if it hasn't exited after a few seconds.
func (s *Session) Stop() {
	s.once.Do(func() {
		close(s.stopped)
		pgid := -s.cmd.Process.Pid
		_ = syscall.Kill(pgid, syscall.SIGINT)
		go func() {
			time.Sleep(3 * time.Second)
			_ = syscall.Kill(pgid, syscall.SIGKILL)
		}()
	})
}
