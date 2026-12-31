package main

// Native, read-only Starship context. No third-party dependencies.
// The CLI preserves the original directory, node, python and repo modes.
import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

var pinFiles = map[string][]string{
	"node": {".node-version", ".nvmrc"}, "python": {".python-version"},
}
var projectFiles = map[string][]string{
	"node":   {"package.json", "node_modules"},
	"python": {"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt", "Pipfile", "poetry.lock"},
}

// Context memoizes discovery within one invocation, never across prompts.
type Context struct {
	cwd, home                     string
	parents                       []string
	marker, root, common          string
	discovered, queried, override bool
	deadline                      time.Time
}

func newContext() (*Context, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	// os.Getwd may honor logical PWD; Python Path.cwd uses physical paths.
	if p, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = p
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		home = filepath.Clean(home)
	}
	c := &Context{cwd: cwd, home: home, deadline: time.Now().Add(700 * time.Millisecond)}
	for _, key := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_CEILING_DIRECTORIES", "GIT_DISCOVERY_ACROSS_FILESYSTEM"} {
		if _, ok := os.LookupEnv(key); ok {
			c.override = true
			break
		}
	}
	return c, nil
}

func clean(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if unicode.IsPrint(r) {
			b.WriteRune(r)
			n++
			if n == 160 {
				break
			}
		}
	}
	return b.String()
}

// Bounded UTF-8 reads, nonblocking open and regular-file check.
// Never execute or load configuration as code.
func readPrefix(path string, limit int) string {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return ""
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	reader := bufio.NewReader(f)
	var b strings.Builder
	for i := 0; i < limit; i++ {
		r, size, err := reader.ReadRune()
		if err == io.EOF {
			break
		}
		if err != nil || (r == utf8.RuneError && size == 1) {
			return ""
		}
		// Python text-mode universal newline translation.
		if r == '\r' {
			if next, _ := reader.Peek(1); len(next) == 1 && next[0] == '\n' {
				reader.Discard(1)
			}
			r = '\n'
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isSpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }
func splitLines(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		switch r {
		case '\n', '\r', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			return true
		}
		return false
	})
}
func uncomment(s string) string { return strings.TrimFunc(strings.SplitN(s, "#", 2)[0], isSpace) }

func firstValue(text string) string {
	for _, line := range splitLines(text) {
		if v := uncomment(line); v != "" {
			return v
		}
	}
	return ""
}

// Preserve the original limited mise syntax, not an unrelated TOML parser.
func miseValue(text, kind string) string {
	header := regexp.MustCompile("(?m)^\\[tools\\][\\p{Z}\\t\\n\\r\\f\\v\\x1c-\\x1f\\x{85}]*\\n")
	loc := header.FindStringIndex(text)
	if loc == nil {
		return ""
	}
	section := text[loc[1]:]
	if i := strings.Index(section, "\n["); i >= 0 {
		section = section[:i+1]
	}
	if strings.HasPrefix(section, "[") {
		return ""
	}
	ws := "[\\p{Z}\\t\\n\\r\\f\\v\\x1c-\\x1f\\x{85}]"
	pattern := regexp.MustCompile("(?m)^" + ws + "*" + regexp.QuoteMeta(kind) + ws + "*=" + ws + "*[\"']([^\"']+)[\"']")
	m := pattern.FindStringSubmatch(section)
	if len(m) == 2 && m[1] != "system" {
		return clean(m[1])
	}
	return ""
}

func folderPin(folder, kind string) string {
	for _, name := range pinFiles[kind] {
		if v := firstValue(readPrefix(filepath.Join(folder, name), 4096)); v != "" && v != "system" {
			return clean(v)
		}
	}
	key := kind
	if kind == "node" {
		key = "nodejs"
	}
	for _, line := range splitLines(readPrefix(filepath.Join(folder, ".tool-versions"), 4096)) {
		f := strings.FieldsFunc(uncomment(line), isSpace)
		if len(f) > 1 && f[0] == key && f[1] != "system" {
			return clean(f[1])
		}
	}
	for _, name := range []string{"mise.toml", ".mise.toml"} {
		if text := readPrefix(filepath.Join(folder, name), 8192); text != "" {
			if v := miseValue(text, kind); v != "" {
				return v
			}
		}
	}
	return ""
}

func (c *Context) ancestorList() []string {
	if c.parents == nil {
		c.parents = []string{c.cwd}
		for p := c.cwd; ; {
			next := filepath.Dir(p)
			if next == p {
				break
			}
			c.parents = append(c.parents, next)
			p = next
		}
	}
	return c.parents
}
func (c *Context) index(p string) int {
	for i, v := range c.ancestorList() {
		if p == v {
			return i
		}
	}
	return -1
}
func (c *Context) findMarker() string {
	if !c.discovered {
		c.discovered = true
		for _, p := range c.ancestorList() {
			if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil {
				c.marker = p
				break
			}
		}
	}
	return c.marker
}

func (c *Context) run(args ...string) string {
	remaining := time.Until(c.deadline)
	if remaining <= 0 {
		return ""
	}
	if remaining > 350*time.Millisecond {
		remaining = 350 * time.Millisecond
	}
	ctx, cancel := context.WithTimeout(context.Background(), remaining)
	defer cancel()
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.WaitDelay = 50 * time.Millisecond
	out, err := cmd.Output()
	if err != nil || !utf8.Valid(out) {
		return ""
	}
	return strings.TrimFunc(string(out), isSpace)
}
func realPath(p string) string {
	p, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	if q, err := filepath.EvalSymlinks(p); err == nil {
		return q
	}
	return p
}

func (c *Context) git() (string, string) {
	if !c.queried {
		c.queried = true
		if c.override || c.findMarker() != "" {
			lines := splitLines(c.run("git", "rev-parse", "--show-toplevel", "--git-common-dir"))
			if len(lines) == 2 {
				c.root = realPath(lines[0])
				c.common = realPath(lines[1])
			}
		}
	}
	return c.root, c.common
}
func (c *Context) folders() []string {
	bound := ""
	if c.override {
		bound, _ = c.git()
		if bound == "" {
			bound = c.home
		}
	} else if h := c.index(c.home); h >= 0 {
		bound = c.home
		if m := c.index(c.findMarker()); m > h {
			bound = c.marker
		}
	}
	p := c.ancestorList()
	if i := c.index(bound); i >= 0 {
		return p[:i+1]
	}
	return p
}
func (c *Context) contains(folder string) bool {
	i := c.index(folder)
	if i == 0 {
		return true
	}
	if !c.override {
		m, h := c.index(c.findMarker()), c.index(c.home)
		if (m < 0 || i <= m) && (h < 0 || i <= h) {
			return true
		}
	}
	root, _ := c.git()
	if root == "" {
		root = c.home
	}
	b := c.index(root)
	return b < 0 || i <= b
}

func (c *Context) pin(kind string) string {
	for _, folder := range c.folders() {
		if v := folderPin(folder, kind); v != "" {
			if c.contains(folder) {
				return v
			}
			return ""
		}
	}
	return ""
}
func (c *Context) relevant(kind string) bool {
OUTER:
	for _, folder := range c.folders() {
		for _, name := range projectFiles[kind] {
			if _, err := os.Stat(filepath.Join(folder, name)); err == nil {
				if c.contains(folder) {
					return true
				}
				break OUTER
			}
		}
	}
	if kind == "python" {
		f, err := os.Open(c.cwd)
		if err != nil {
			return false
		}
		defer f.Close()
		for {
			names, err := f.Readdirnames(128)
			for _, name := range names {
				if strings.HasSuffix(name, ".py") || strings.HasSuffix(name, ".ipynb") {
					return true
				}
			}
			if err != nil {
				break
			}
		}
	}
	return false
}
func pathName(s string) string {
	p := strings.Split(s, "/")
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] != "" && p[i] != "." {
			return p[i]
		}
	}
	return ""
}

func (c *Context) repo() string {
	_, common := c.git()
	if common == "" {
		return ""
	}
	name := pathName(common)
	if name == ".git" {
		return clean(pathName(filepath.Dir(common)))
	}
	return clean(strings.TrimSuffix(name, ".git"))
}
func (c *Context) shortEnvironment(name, label string) string {
	root, _ := c.git()
	if name != "" && (name == c.repo() || (root != "" && name == pathName(root))) {
		return label
	}
	return clean(name)
}
func (c *Context) directory() string {
	var parts []string
	if c.home != "" && c.cwd == c.home {
		parts = []string{"~"}
	} else if c.home != "" && strings.HasPrefix(c.cwd, strings.TrimSuffix(c.home, "/")+"/") {
		parts = append([]string{"~"}, strings.Split(c.cwd[len(strings.TrimSuffix(c.home, "/"))+1:], "/")...)
	} else if c.cwd == "/" {
		parts = []string{"/"}
	} else {
		parts = append([]string{"/"}, strings.Split(strings.TrimPrefix(c.cwd, "/"), "/")...)
	}
	depth, err := strconv.Atoi(strings.TrimSpace(os.Getenv("VL_PATH_DEPTH")))
	if err != nil || depth < 4 {
		depth = 4
	}
	if len(parts)-1 > depth {
		anchor := 2
		if len(parts) > 2 && parts[0] == "/" && parts[1] == "Volumes" {
			anchor = 3
		}
		if len(parts) > anchor+2 {
			short := append([]string{}, parts[:anchor]...)
			short = append(short, "…")
			parts = append(short, parts[len(parts)-2:]...)
			_ = short
		}
	}
	return clean(strings.ReplaceAll(strings.Join(parts, "/"), "//", "/"))
}

func (c *Context) value(mode string) string {
	switch mode {
	case "directory":
		return c.directory()
	case "repo":
		return c.repo()
	case "python":
		if v := os.Getenv("VIRTUAL_ENV"); v != "" {
			return c.shortEnvironment(pathName(v), "venv")
		}
		v := os.Getenv("CONDA_DEFAULT_ENV")
		if v == "" {
			v = os.Getenv("CONDA_PREFIX")
		}
		if v != "" {
			return c.shortEnvironment(pathName(v), "conda")
		}
	case "node":
	default:
		return ""
	}
	if v := c.pin(mode); v != "" {
		if mode == "python" {
			return c.shortEnvironment(v, "venv")
		}
		return v
	}
	if os.Getenv("VL_RUNTIME_PROBE") != "1" || !c.relevant(mode) {
		return ""
	}
	commands := [][]string{{"node", "--version"}}
	if mode == "python" {
		commands = [][]string{{"python", "--version"}, {"python3", "--version"}}
	}
	version := regexp.MustCompile("[\\p{Nd}]+\\.[\\p{Nd}]+(?:\\.[\\p{Nd}]+)?[^\\p{Z}\\t\\n\\r\\f\\v\\x1c-\\x1f\\x{85}]*")
	for _, cmd := range commands {
		if v := version.FindString(c.run(cmd...)); v != "" {
			return v
		}
	}
	return ""
}

func main() {
	if len(os.Args) != 2 {
		return
	}
	c, err := newContext()
	if err != nil {
		return
	}
	fmt.Print(c.value(os.Args[1]))
}
