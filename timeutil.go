package main

import (
	"os"
	"time"
)

func nowMillis() int64 {
	return time.Now().UnixNano() / int64(time.Millisecond)
}

func timeToMillis(t time.Time) int64 {
	return t.UnixNano() / int64(time.Millisecond)
}

func unixMillisToTime(ms int64) time.Time {
	return time.Unix(ms/1000, (ms%1000)*int64(time.Millisecond))
}

func durationMillis(d time.Duration) int64 {
	return int64(d / time.Millisecond)
}

func fileModeType(m os.FileMode) os.FileMode {
	return m & os.ModeType
}
