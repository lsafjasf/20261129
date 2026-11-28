package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"dvdifo"
)

type result struct {
	Title    int                    `json:"title"`
	Angle    int                    `json:"angle,omitempty"`
	Chapter  *dvdifo.ChapterTarget  `json:"chapter,omitempty"`
	Chapters []dvdifo.ChapterTarget `json:"chapters,omitempty"`
}

func main() {
	title := flag.Int("title", 1, "one-based VTS title number")
	chapter := flag.Int("chapter", 0, "one-based chapter; 0 lists all chapters")
	angle := flag.Int("angle", 1, "one-based angle used for chapter resolution")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "usage: %s [flags] VTS_01_0.IFO\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}

	ifo, err := dvdifo.Open(flag.Arg(0))
	if err != nil {
		fail(err)
	}
	var out result
	out.Title = *title
	if *chapter == 0 {
		if *angle != 1 {
			fail(fmt.Errorf("-angle requires -chapter"))
		}
		chapters, err := ifo.Chapters(*title)
		if err != nil {
			fail(err)
		}
		out.Chapters = chapters
	} else {
		target, err := ifo.ResolveChapter(*title, *chapter, *angle)
		if err != nil {
			fail(err)
		}
		out.Angle = *angle
		out.Chapter = &target
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
