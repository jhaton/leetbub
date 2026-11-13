// Package voice runs an external full-duplex voice model (PersonaPlex via
// personaplex-mlx's local mode) as a child process. The child owns the
// microphone and speakers; leetbub only starts, monitors and stops it.
package voice

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

type EventKind int

const (
	EventReady EventKind = iota // model loaded, audio streaming
	EventExit                   // process ended; Err is set unless stopped
)

type Event struct {
	Kind EventKind
	Err  error
}

type Session struct {
	cmd     *exec.Cmd
	events  chan Event
	stopped chan struct{}
	done    chan struct{} // closed once the process has been reaped
	once    sync.Once

	mu     sync.Mutex
	stderr []string // last lines, for error reports
}

// Start launches argv plus --voice and --text-prompt. The model's text output
// is discarded (stdout goes to the null device).
func Start(argv []string, voiceName, prompt string) (*Session, error) {
	if len(argv) == 0 {
		return nil, errors.New("voice command is empty")
	}
	args := append(append([]string(nil), argv[1:]...), "--voice", voiceName, "--text-prompt", prompt)
	cmd := exec.Command(argv[0], args...)
	// Own process group so Stop reaches the multiprocessing children too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s := &Session{cmd: cmd, events: make(chan Event, 4), stopped: make(chan struct{}), done: make(chan struct{})}

	go func() {
		s.readLogs(stderr) // returns when the process closes stderr
		err := cmd.Wait()
		// Reap any multiprocessing workers that outlived the main process.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		close(s.done)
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

// Exited reports whether the process has been reaped.
func (s *Session) Exited() bool {
	select {
	case <-s.done:
		return true
	default:
		return false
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
			select {
			case <-s.done:
			case <-time.After(3 * time.Second):
				_ = syscall.Kill(pgid, syscall.SIGKILL)
			}
		}()
	})
}

// Close stops the session and waits up to two seconds for it to exit before
// killing it, so nothing outlives leetbub (used on quit).
func (s *Session) Close() {
	s.Stop()
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
		_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
	}
}

// Voices are PersonaPlex's bundled voice presets: NAT* are natural
// conversational voices, VAR* a wider variety; F/M female/male.
var Voices = []string{
	"NATF0", "NATF1", "NATF2", "NATF3",
	"NATM0", "NATM1", "NATM2", "NATM3",
	"VARF0", "VARF1", "VARF2", "VARF3", "VARF4",
	"VARM0", "VARM1", "VARM2", "VARM3", "VARM4",
}

// Resolve maps "random" (or "") to a random preset and passes others through.
func Resolve(name string) string {
	if name == "" || strings.EqualFold(name, "random") {
		return Voices[rand.IntN(len(Voices))]
	}
	return strings.ToUpper(name)
}
