package main

import (
	"io/ioutil"
	"os"
	"testing"
)

var (
	testCleanupFuncs []func()
	testTempDirs     []string
)

func testTempDir(t *testing.T) string {
	t.Helper()
	dir, err := ioutil.TempDir("", "usb-ai-agent-test-")
	if err != nil {
		t.Fatalf("TempDir: %v", err)
	}
	testTempDirs = append(testTempDirs, dir)
	return dir
}

func registerTestCleanup(f func()) {
	testCleanupFuncs = append(testCleanupFuncs, f)
}

func TestMain(m *testing.M) {
	code := m.Run()
	for i := len(testCleanupFuncs) - 1; i >= 0; i-- {
		testCleanupFuncs[i]()
	}
	for _, d := range testTempDirs {
		_ = os.RemoveAll(d)
	}
	os.Exit(code)
}
