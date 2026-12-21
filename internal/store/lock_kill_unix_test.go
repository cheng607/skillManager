//go:build !windows

package store

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// lockHelperEnv marks the child process that takes the lock and sits there
// until it is killed.
const lockHelperEnv = "SKILLM_TEST_LOCK_HELPER"

// This is the whole reason flock replaced the O_EXCL file: a writer killed
// mid-transaction must not wedge every later command. The store-level test
// (TestGlobalLockIsExclusiveAndReusable) proves exclusivity inside one process;
// only a real SIGKILL proves the kernel releases the lock on death, which is
// the property the Windows branch gets from LockFileEx.
func TestKilledHolderReleasesLock(t *testing.T) {
	if path := os.Getenv(lockHelperEnv); path != "" {
		holdLockUntilKilled(t, path)
		return
	}

	path := filepath.Join(t.TempDir(), "lock")
	cmd := exec.Command(os.Args[0], "-test.run=TestKilledHolderReleasesLock")
	cmd.Env = append(os.Environ(), lockHelperEnv+"="+path)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	})

	locked := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			if strings.TrimSpace(sc.Text()) == "locked" {
				close(locked)
				return
			}
		}
	}()
	select {
	case <-locked:
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatal("子进程 30s 内没有拿到锁")
	}

	// Still held while the child lives: otherwise the test proves nothing.
	if _, err := acquireOSLock(path); err == nil {
		t.Fatal("子进程持锁期间，父进程不应拿到锁")
	}

	_ = cmd.Process.Kill() // SIGKILL: no cleanup code gets to run
	_ = cmd.Wait()

	l, err := acquireOSLock(path)
	if err != nil {
		t.Fatalf("被杀进程的锁没有释放，后续命令会一直 E_LOCKED：%v", err)
	}
	if err := l.release(); err != nil {
		t.Fatalf("release: %v", err)
	}
	// The lock file itself must survive: deleting it is how a second process
	// ends up locking a different inode than the first.
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("锁文件应保留在磁盘上：%v", err)
	}
}

func holdLockUntilKilled(t *testing.T, path string) {
	t.Helper()
	l, err := acquireOSLock(path)
	if err != nil {
		t.Fatalf("helper acquire: %v", err)
	}
	_ = l
	os.Stdout.WriteString("locked\n")
	for {
		time.Sleep(time.Hour)
	}
}
