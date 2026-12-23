package builder

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// DevOptions configures the local development server and file watcher.
type DevOptions struct {
	RepoRoot        string
	OutputDir       string // Defaults to ".build/dev-dist"
	Addr            string // Defaults to "127.0.0.1:8080"
	IncludeDrafts   bool
	IncludeExamples bool
	SnoopyBin       string
	PollInterval    time.Duration // Defaults to 500ms
	Stdout          io.Writer
	Stderr          io.Writer
}

// DevServer runs the local preview server with automatic polling rebuilds until
// interrupted by SIGINT or SIGTERM.
func DevServer(opts DevOptions) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return DevServerContext(ctx, opts)
}

// DevServerContext runs the local preview server until ctx is cancelled.
func DevServerContext(ctx context.Context, opts DevOptions) error {
	repoRoot := opts.RepoRoot
	if repoRoot == "" {
		repoRoot = "."
	}
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return fmt.Errorf("resolve repo root: %w", err)
	}

	outputDir := opts.OutputDir
	if outputDir == "" {
		outputDir = filepath.Join(".build", "dev-dist")
	}
	absOutput := resolvePath(absRoot, outputDir)

	addr := opts.Addr
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = 500 * time.Millisecond
	}
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	defer ln.Close()

	actualAddr := ln.Addr().String()
	baseURL := "http://" + actualAddr

	var mu sync.RWMutex

	runBuild := func() (*BuildResult, error) {
		mu.Lock()
		defer mu.Unlock()
		return Build(BuildOptions{
			RepoRoot:        absRoot,
			OutputDir:       absOutput,
			BaseURL:         baseURL,
			Preview:         false,
			IncludeDrafts:   opts.IncludeDrafts,
			IncludeExamples: opts.IncludeExamples,
			SnoopyBin:       opts.SnoopyBin,
			Validate:        false,
		})
	}

	res, err := runBuild()
	if err != nil {
		return fmt.Errorf("initial dev build failed: %w", err)
	}
	fmt.Fprintf(stdout, "Built dev site (%d articles: %d published, %d drafts, %d examples) in %s\n",
		res.ArticleCount, res.PublishedCount, res.DraftCount, res.ExampleCount, res.Duration.Round(time.Millisecond))
	fmt.Fprintf(stdout, "Serving on %s (watching site.yaml, articles/, drafts/, examples/, templates/, assets/)\n", baseURL)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		mu.RLock()
		defer mu.RUnlock()
		serveStaticFile(w, r, absOutput)
	})

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	serverErrCh := make(chan error, 1)
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrCh <- err
		}
		close(serverErrCh)
	}()

	watchTargets := []string{
		filepath.Join(absRoot, "site.yaml"),
		filepath.Join(absRoot, "articles"),
		filepath.Join(absRoot, "drafts"),
		filepath.Join(absRoot, "examples"),
		filepath.Join(absRoot, "templates"),
		filepath.Join(absRoot, "assets"),
	}
	prevSnap := takeSnapshot(watchTargets)

	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutdownCtx)
			return nil
		case srvErr := <-serverErrCh:
			return srvErr
		case <-ticker.C:
			currSnap := takeSnapshot(watchTargets)
			if snapshotsEqual(prevSnap, currSnap) {
				continue
			}
			prevSnap = currSnap
			fmt.Fprintln(stdout, "Changes detected, rebuilding...")
			res, err := runBuild()
			if err != nil {
				fmt.Fprintf(stderr, "Rebuild failed: %v\n", err)
				continue
			}
			fmt.Fprintf(stdout, "Rebuilt (%d articles: %d published, %d drafts, %d examples) in %s\n",
				res.ArticleCount, res.PublishedCount, res.DraftCount, res.ExampleCount, res.Duration.Round(time.Millisecond))
		}
	}
}

func serveStaticFile(w http.ResponseWriter, r *http.Request, outputDir string) {
	w.Header().Set("Cache-Control", "no-store")

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		return
	}

	reqPath := r.URL.Path
	if reqPath == "" {
		reqPath = "/"
	}
	cleanRel := strings.TrimPrefix(filepath.Clean("/"+reqPath), "/")
	target := filepath.Join(outputDir, filepath.FromSlash(cleanRel))

	// Ensure target stays inside outputDir.
	rel, err := filepath.Rel(outputDir, target)
	if err != nil || strings.HasPrefix(rel, "..") {
		serveNotFound(w, r, outputDir)
		return
	}

	info, err := os.Stat(target)
	if err != nil {
		serveNotFound(w, r, outputDir)
		return
	}

	if info.IsDir() {
		// Redirect /blog -> /blog/ so relative asset & page links resolve properly.
		if !strings.HasSuffix(reqPath, "/") {
			http.Redirect(w, r, reqPath+"/", http.StatusFound)
			return
		}
		indexPath := filepath.Join(target, "index.html")
		idxInfo, idxErr := os.Stat(indexPath)
		if idxErr != nil || idxInfo.IsDir() {
			serveNotFound(w, r, outputDir)
			return
		}
		http.ServeFile(w, r, indexPath)
		return
	}

	http.ServeFile(w, r, target)
}

func serveNotFound(w http.ResponseWriter, r *http.Request, outputDir string) {
	w.Header().Set("Cache-Control", "no-store")
	notFoundPath := filepath.Join(outputDir, "404.html")
	data, err := os.ReadFile(notFoundPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

type fileStamp struct {
	size    int64
	modTime int64
}

func takeSnapshot(targets []string) map[string]fileStamp {
	snap := make(map[string]fileStamp)
	for _, target := range targets {
		info, err := os.Stat(target)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			snap[target] = fileStamp{size: info.Size(), modTime: info.ModTime().UnixNano()}
			continue
		}
		_ = filepath.WalkDir(target, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if path != target && strings.HasPrefix(entry.Name(), ".") {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.IsDir() {
				return nil
			}
			fi, err := entry.Info()
			if err != nil {
				return nil
			}
			snap[path] = fileStamp{size: fi.Size(), modTime: fi.ModTime().UnixNano()}
			return nil
		})
	}
	return snap
}

func snapshotsEqual(a, b map[string]fileStamp) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if bv, ok := b[k]; !ok || bv != v {
			return false
		}
	}
	return true
}
