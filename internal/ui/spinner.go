package ui

import (
	"fmt"
	"io"
	"time"
)

var frames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Spinner shows that something is under way. It draws only on a terminal;
// elsewhere it stays silent and the caller's final line says what happened.
type Spinner struct {
	w      io.Writer
	active bool
	text   func() string
	stop   chan struct{}
	done   chan struct{}
}

// StartSpinner starts a spinner on w (normally stderr) when tty is true.
func StartSpinner(w io.Writer, tty bool, text string) *Spinner {
	return StartProgress(w, tty, func() string { return text })
}

// StartProgress is a spinner whose text is asked for again on every frame.
func StartProgress(w io.Writer, tty bool, text func() string) *Spinner {
	s := &Spinner{w: w, active: tty, text: text, stop: make(chan struct{}), done: make(chan struct{})}
	if !tty {
		close(s.done)
		return s
	}
	go func() {
		defer close(s.done)
		tick := time.NewTicker(90 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; i++ {
			fmt.Fprintf(s.w, "\r\033[K%s %s", Accent.Render(frames[i%len(frames)]), s.text())
			select {
			case <-s.stop:
				fmt.Fprint(s.w, "\r\033[K")
				return
			case <-tick.C:
			}
		}
	}()
	return s
}

// Stop clears the spinner's line.
func (s *Spinner) Stop() {
	if s.active {
		select {
		case <-s.stop:
		default:
			close(s.stop)
		}
	}
	<-s.done
}
