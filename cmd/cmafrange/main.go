package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	byterange "github.com/lsafjasf/20261129"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

type options struct {
	manifest string
	media    string
	maps     stringList
	fix      bool
	out      string
	asJSON   bool
}

type jsonOutput struct {
	Report         *byterange.AuditReport  `json:"report"`
	Repair         *byterange.RepairResult `json:"repair,omitempty"`
	Output         string                  `json:"output,omitempty"`
	MediaUnchanged bool                    `json:"media_unchanged"`
}

func main() {
	code, err := run(os.Args[1:], os.Stdout, os.Stderr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	if code != 0 {
		os.Exit(code)
	}
}

func run(args []string, stdout, stderr io.Writer) (int, error) {
	var opt options
	fs := flag.NewFlagSet("cmafrange", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&opt.manifest, "manifest", "", "HLS playlist path (required)")
	fs.StringVar(&opt.media, "media", "", "use this media file for every playlist URI")
	fs.Var(&opt.maps, "map", "map a URI to a local media path (uri=path, repeatable)")
	fs.BoolVar(&opt.fix, "fix", false, "write a repaired playlist; never modifies media")
	fs.StringVar(&opt.out, "out", "", "repaired playlist path (default: <manifest>.fixed)")
	fs.BoolVar(&opt.asJSON, "json", false, "emit a JSON report")
	if err := fs.Parse(args); err != nil {
		return 1, err
	}
	if opt.manifest == "" {
		fs.Usage()
		return 1, errors.New("-manifest is required")
	}
	if fs.NArg() != 0 {
		return 1, fmt.Errorf("unexpected arguments: %s", strings.Join(fs.Args(), " "))
	}

	data, err := os.ReadFile(opt.manifest)
	if err != nil {
		return 1, fmt.Errorf("read manifest: %w", err)
	}
	playlist, err := byterange.ParsePlaylist(data)
	if err != nil {
		return 1, fmt.Errorf("parse manifest: %w", err)
	}
	if len(playlist.Ranges) == 0 {
		return 1, errors.New("manifest contains no byte ranges")
	}

	uriPaths, err := parseMap(opt.maps)
	if err != nil {
		return 1, err
	}
	resolver := newResolver(filepath.Dir(opt.manifest), opt.media, uriPaths)
	defer resolver.Close()

	report, err := byterange.AuditPlaylist(playlist, resolver.Resolve)
	if err != nil {
		return 1, fmt.Errorf("audit: %w", err)
	}

	out := jsonOutput{Report: report, MediaUnchanged: true}
	status := 0
	if len(report.Issues) != 0 {
		status = 2
	}
	if opt.fix {
		if opt.out == "" {
			opt.out = opt.manifest + ".fixed"
		}
		if sameFile(opt.out, opt.media) {
			return 1, errors.New("-out must not point at the media payload")
		}
		if err := checkOutputPath(opt.out, opt.media, uriPaths, resolver.resolvedPaths()); err != nil {
			return 1, err
		}
		repair, err := byterange.RepairPlaylist(playlist, resolver.Resolve)
		if err != nil {
			return 1, fmt.Errorf("repair: %w", err)
		}
		out.Repair = repair
		out.Output = opt.out
		status = 0
		if len(repair.RemainingIssues) > 0 || len(repair.Unresolved) > 0 {
			status = 2
		}
		if err := writeManifest(opt.out, opt.manifest, playlist.Render()); err != nil {
			return 1, err
		}
	}

	if opt.asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			return 1, err
		}
	} else {
		printText(stdout, report, out.Repair, opt.out)
	}
	return status, nil
}

func parseMap(values []string) (map[string]string, error) {
	result := make(map[string]string)
	for _, value := range values {
		i := strings.IndexByte(value, '=')
		if i <= 0 || i == len(value)-1 {
			return nil, fmt.Errorf("invalid -map %q, want uri=path", value)
		}
		result[value[:i]] = value[i+1:]
	}
	return result, nil
}

var errNotRegular = errors.New("not a regular file")

type resolver struct {
	baseDir  string
	override string
	maps     map[string]string
	files    map[string]*os.File
}

func newResolver(baseDir, override string, maps map[string]string) *resolver {
	return &resolver{baseDir: baseDir, override: override, maps: maps, files: make(map[string]*os.File)}
}

func (r *resolver) Resolve(uri string) (byterange.Media, error) {
	path, err := r.localPath(uri)
	if err != nil {
		return byterange.Media{}, err
	}
	f, ok := r.files[path]
	if !ok {
		f, err = os.Open(path)
		if err != nil {
			return byterange.Media{}, err
		}
		r.files[path] = f
	}
	info, err := f.Stat()
	if err != nil {
		return byterange.Media{}, err
	}
	if !info.Mode().IsRegular() {
		return byterange.Media{}, fmt.Errorf("%s: %w", path, errNotRegular)
	}
	return byterange.Media{Reader: f, Size: uint64(info.Size())}, nil
}

func (r *resolver) localPath(uri string) (string, error) {
	if path, ok := r.maps[uri]; ok {
		return path, nil
	}
	if r.override != "" {
		return r.override, nil
	}
	u, err := url.Parse(uri)
	if err != nil {
		return "", fmt.Errorf("parse URI %q: %w", uri, err)
	}
	if u.Scheme != "" {
		return "", fmt.Errorf("URI %q is not local; use -map %s=path", uri, uri)
	}
	path, err := url.PathUnescape(u.Path)
	if err != nil {
		return "", fmt.Errorf("unescape URI %q: %w", uri, err)
	}
	if path == "" {
		return "", fmt.Errorf("URI %q has no local path", uri)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(r.baseDir, path)
	}
	return path, nil
}

func (r *resolver) Close() {
	for _, f := range r.files {
		_ = f.Close()
	}
}

func (r *resolver) resolvedPaths() []string {
	paths := make([]string, 0, len(r.files))
	for path := range r.files {
		paths = append(paths, path)
	}
	return paths
}

func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if ai, errA := os.Stat(a); errA == nil {
		if bi, errB := os.Stat(b); errB == nil {
			return os.SameFile(ai, bi)
		}
	}
	aa, errA := filepath.Abs(a)
	bb, errB := filepath.Abs(b)
	return errA == nil && errB == nil && filepath.Clean(aa) == filepath.Clean(bb)
}

func checkOutputPath(out, media string, maps map[string]string, resolved []string) error {
	if sameFile(out, media) {
		return errors.New("-out must not point at the media payload")
	}
	for _, path := range maps {
		if sameFile(out, path) {
			return errors.New("-out must not point at the media payload")
		}
	}
	for _, path := range resolved {
		if sameFile(out, path) {
			return errors.New("-out must not point at the media payload")
		}
	}
	return nil
}

func writeManifest(out, source string, data []byte) error {
	mode := os.FileMode(0o644)
	if info, err := os.Stat(source); err == nil {
		mode = info.Mode().Perm()
	}
	return os.WriteFile(out, data, mode)
}

func printText(w io.Writer, report *byterange.AuditReport, repair *byterange.RepairResult, output string) {
	for _, resource := range report.Resources {
		fmt.Fprintf(w, "%s (%d bytes, %d boxes, %d fragments)\n",
			resource.URI, resource.Size, len(resource.Boxes), len(resource.Fragments))
		for _, r := range resource.Ranges {
			moof := "-"
			if len(r.Moofs) > 0 {
				moof = fmt.Sprintf("%d", r.Moofs[0].Start)
			}
			mdat := "-"
			if len(r.Mdats) > 0 {
				mdat = fmt.Sprintf("%d", r.Mdats[0].Start)
			}
			fmt.Fprintf(w, "  range %d %-7s [%d,%d) fragment=%d moof=%s mdat=%s\n",
				r.Index, r.Kind, r.Range.Offset, r.End, r.Fragment, moof, mdat)
		}
	}

	counts := report.IssuesByKind()
	if len(report.Issues) == 0 {
		fmt.Fprintln(w, "issues: none")
	} else {
		fmt.Fprintf(w, "issues: %d (%d overlap, %d gap, %d out-of-bounds)\n",
			len(report.Issues), counts[byterange.IssueOverlap],
			counts[byterange.IssueGap], counts[byterange.IssueOutOfBounds])
		for _, issue := range report.Issues {
			fmt.Fprintf(w, "  %s: %s\n", issue.Kind, issue.Message)
		}
	}
	for _, warning := range report.Warnings {
		fmt.Fprintln(w, "warning:", warning)
	}

	if repair != nil {
		fmt.Fprintf(w, "repair: %d range(s) changed, %d unresolved\n",
			len(repair.Fixes), len(repair.Unresolved))
		for _, fix := range repair.Fixes {
			fmt.Fprintf(w, "  range %d: %s -> %s\n", fix.Index, fix.Old, fix.New)
		}
		for _, unresolved := range repair.Unresolved {
			fmt.Fprintln(w, "  unresolved:", unresolved)
		}
		if len(repair.RemainingIssues) == 0 && len(repair.Unresolved) == 0 {
			fmt.Fprintln(w, "  all byte ranges are valid")
		}
		if output != "" {
			fmt.Fprintln(w, "wrote manifest:", output)
		}
	}
	fmt.Fprintln(w, "media payload unchanged")
}
