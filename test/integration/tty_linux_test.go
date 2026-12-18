//go:build integration && linux

package integration

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

// openPTY opens a pseudo-terminal pair on Linux.
func openPTY() (master, slave *os.File, err error) {
	master, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	fd := int(master.Fd())
	if err := unix.IoctlSetPointerInt(fd, unix.TIOCSPTLCK, 0); err != nil {
		master.Close()
		return nil, nil, err
	}
	n, err := unix.IoctlGetInt(fd, unix.TIOCGPTN)
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	slave, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	return master, slave, nil
}

// gowecTTY runs gowec with a terminal on stdin and types answer at its
// question. The question is written to stderr, which stays a pipe here.
func gowecTTY(t *testing.T, a *api, answer string, args ...string) result {
	t.Helper()
	master, slave, err := openPTY()
	if err != nil {
		t.Skipf("no pseudo-terminal: %v", err)
	}
	defer master.Close()
	home := t.TempDir()
	cmd := exec.Command(bin, args...)
	cmd.Env = []string{"HOME=" + home, "GOWEC_CONFIG=" + filepath.Join(home, "config.yaml"),
		"GOWEC_TOKEN=" + token, "GOWEC_API_URL=" + a.srv.URL, "NO_COLOR=1", "PATH=" + os.Getenv("PATH"),
		"HTTPS_PROXY=" + deadProxy, "HTTP_PROXY=" + deadProxy}
	var out, errb bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, &out, &errb
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if _, err := master.Write([]byte(answer + "\n")); err != nil {
		t.Fatal(err)
	}
	err = cmd.Run()
	slave.Close()
	res := result{Out: out.String(), Err: errb.String()}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		res.Code = exit.ExitCode()
	case err != nil:
		t.Fatalf("running gowec: %v", err)
	}
	t.Logf("$ gowec %s   (on a terminal, answering %q)\n%s", strings.Join(args, " "), answer, res)
	return res
}

// #21: the question names what was found, with its state and address, so a
// bare id in a delete question confirms something; and "no" sends nothing.
func TestIssue21_QuestionNamesTheTarget(t *testing.T) {
	a := confirmWorld(t)
	r := gowecTTY(t, a, "n", "vm", "delete", vmID)
	wantIn(t, r.Err, "question", "my-vm", "Running", "203.0.113.10")
	wantCode(t, r, 1) // answered no
	wantNoWrites(t, a)
}

// #10: on a terminal, detaching a boot disk is a question naming its VM.
func TestIssue10_BootDiskQuestionNamesTheVM(t *testing.T) {
	a := volumes(t)
	r := gowecTTY(t, a, "n", "volume", "detach", "my-vm-root")
	wantIn(t, r.Err, "question", "boot disk", "my-vm")
	wantNoWrites(t, a)
}

// On a terminal, vm create shows the name and the size's price and asks.
// "no" sends nothing; "yes" sends the one keyed call.
func TestSpend_VMCreateAsksOnATerminal(t *testing.T) {
	a := spendWorld(t)
	a.on("POST", "/machines", accepted(jobID, vmID))
	a.job(jobID, "succeeded", vmID)
	r := gowecTTY(t, a, "n", vmCreate...)
	wantIn(t, r.Out+r.Err, "the terminal", "web-9", "7.5", "billed")
	if r.Code == 0 {
		t.Errorf("answering no exits 0")
	}
	wantNoWrites(t, a)

	a = spendWorld(t)
	a.on("POST", "/machines", accepted(jobID, vmID))
	a.job(jobID, "succeeded", vmID)
	r = gowecTTY(t, a, "y", vmCreate...)
	wantCode(t, r, 0)
	if w := a.writes(); len(w) != 1 || w[0].Path != "/machines" || w[0].IdemKey == "" {
		t.Errorf("want one keyed POST /machines after a yes, got %v", w)
	}
}
