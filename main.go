// Command subsnag is a command-line tool for finding and downloading subtitles
// from OpenSubtitles for local video files.
package main

import (
	"os"

	"github.com/panakour/subsnag/internal/cli"
)

func main() { os.Exit(cli.Execute()) }
