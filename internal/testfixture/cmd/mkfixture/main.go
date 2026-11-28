package main

import (
	"flag"
	"fmt"
	"os"

	"dvdifo/internal/testfixture"
)

func main() {
	in := flag.String("in", "testdata/angle.json", "fixture description")
	out := flag.String("out", "testdata/angle.ifo", "output IFO image")
	flag.Parse()
	if err := testfixture.BuildFile(*in, *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
