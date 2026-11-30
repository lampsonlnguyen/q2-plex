package shanlingq2

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The real launcher starts a copy of this test executable as the card app.
// Reporting os.Executable checks the path Vault sees, without a shell-script fake.
func TestMain(m *testing.M) {
	if report := os.Getenv("Q2_PLEX_LAUNCHER_REPORT"); report != "" {
		done := make(chan os.Signal, 1)
		ignoreTerm := os.Getenv("Q2_PLEX_LAUNCHER_IGNORE_TERM") == "1"
		if ignoreTerm {
			signal.Ignore(syscall.SIGTERM, syscall.SIGINT)
		} else {
			signal.Notify(done, syscall.SIGTERM, syscall.SIGINT)
		}
		path, err := os.Executable()
		if err == nil {
			err = os.WriteFile(report, []byte(fmt.Sprintf("%s\n%d\n", path, os.Getpid())), 0600)
		}
		if err != nil {
			os.Exit(1)
		}
		if ignoreTerm {
			for {
				time.Sleep(time.Hour)
			}
		}
		<-done
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestLauncherRunsCardBinaryAndStopsBeforeUnmount(t *testing.T) {
	testLauncher(t, false)
}

func TestLauncherKillsHungChildBeforeUnmount(t *testing.T) {
	testLauncher(t, true)
}

func testLauncher(t *testing.T, ignoreTerm bool) {
	t.Helper()
	root := t.TempDir()
	card := filepath.Join(root, ".plex")
	tmp := filepath.Join(root, "tmp")
	for _, dir := range []string{card, tmp} {
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	launcher, err := os.ReadFile("launcher.sh")
	if err != nil {
		t.Fatal(err)
	}
	run := filepath.Join(card, "run")
	if err := os.WriteFile(run, launcher, 0755); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	cardBinary := filepath.Join(card, "q2-plex")
	if err := os.WriteFile(cardBinary, binary, 0755); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(tmp, "report")
	cmd := exec.Command("/bin/sh", run)
	cmd.Env = append(os.Environ(), "Q2_PLEX_TMP="+tmp, "Q2_PLEX_LAUNCHER_REPORT="+report)
	if ignoreTerm {
		cmd.Env = append(cmd.Env, "Q2_PLEX_LAUNCHER_IGNORE_TERM=1")
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("launcher: %v: %s", err, out)
	}
	pidPath := filepath.Join(tmp, "q2-plex")
	var loop, child int
	t.Cleanup(func() {
		if loop > 1 {
			_ = syscall.Kill(loop, syscall.SIGTERM)
		}
		if child > 1 {
			_ = syscall.Kill(child, syscall.SIGKILL)
		}
	})
	waitFor(t, func() bool {
		b, err := os.ReadFile(pidPath)
		if err != nil {
			return false
		}
		loop, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		return loop > 1
	})
	var got string
	waitFor(t, func() bool {
		b, err := os.ReadFile(report)
		if err != nil {
			return false
		}
		fields := strings.Split(strings.TrimSpace(string(b)), "\n")
		if len(fields) != 2 {
			return false
		}
		got = fields[0]
		child, _ = strconv.Atoi(fields[1])
		return child > 1
	})
	want, err := filepath.EvalSymlinks(cardBinary)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := filepath.EvalSymlinks(got)
	if err != nil {
		t.Fatal(err)
	}
	if actual != want {
		t.Fatalf("running executable %q, want card binary %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(tmp, "q2-plex.bin")); !os.IsNotExist(err) {
		t.Fatal("launcher copied the executable out of the card app folder")
	}
	if err := syscall.Kill(loop, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		_, err := os.Stat(pidPath)
		return os.IsNotExist(err) && syscall.Kill(child, 0) == syscall.ESRCH
	})
	loop, child = 0, 0
	if _, err := os.Stat(filepath.Join(tmp, "q2-plex.run")); !os.IsNotExist(err) {
		t.Fatal("launcher script left behind after stop")
	}
}

func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("launcher did not reach the expected state within the firmware's stop window")
}
