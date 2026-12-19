package sshrun

import (
	"regexp"
	"strconv"
	"strings"
)

// statsLimit is how much of the output of rsync --stats the watch keeps. The
// output has only the statistics block when -v is off, and that block is a
// few hundred bytes. The limit stops a long file list from filling memory.
const statsLimit = 64 * 1024

// filesLine and bytesLine match the two lines of rsync --stats that the watch
// shows. GNU rsync 3 writes "Number of regular files
// transferred" and the size as "5,006 bytes", with a comma or a period
// between each set of 3 digits (output_summary in main.c, and --stats and
// --human-readable in rsync.1.md of rsync 3.4.1). Before 3.1.0 the first
// line has no "regular". openrsync, the rsync of macOS, writes "Number of
// files transferred" and "5006 B".
var (
	filesLine = regexp.MustCompile(`(?m)^Number of (?:regular )?files transferred: ([\d,.]+)`)
	bytesLine = regexp.MustCompile(`(?m)^Total transferred file size: ([\d,.]+) (?:bytes|B)\b`)
)

// parseStats reads the files and the bytes that one rsync pass sent, from
// its --stats output. A value that is not in the output is -1, so the caller
// can tell "not known" from "none". A size with a unit other than bytes, as
// with -h, is also -1.
func parseStats(out string) (files, size int64) {
	return statNumber(filesLine, out), statNumber(bytesLine, out)
}

// statNumber returns the first group of re as a number, with the digit
// separators removed. It returns -1 when re does not match.
func statNumber(re *regexp.Regexp, out string) int64 {
	m := re.FindStringSubmatch(out)
	if m == nil {
		return -1
	}
	n, err := strconv.ParseInt(strings.NewReplacer(",", "", ".", "").Replace(m[1]), 10, 64)
	if err != nil {
		return -1
	}
	return n
}
