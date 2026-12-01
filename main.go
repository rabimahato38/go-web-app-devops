package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	addr = "0.0.0.0:8080"
	// After SIGTERM, keep serving (but report not-ready) for this long so Kubernetes
	// can remove the pod from Service endpoints before we stop accepting connections.
	drainDelay = 5 * time.Second
	// Max time to let in-flight requests finish. drainDelay + shutdownTimeout must stay
	// below the pod's terminationGracePeriodSeconds (default 30s).
	shutdownTimeout = 10 * time.Second
)

// shuttingDown flips to true on SIGTERM; /readyz then reports 503.
var shuttingDown atomic.Bool

// Files the app must be able to read to serve its pages.
var requiredFiles = []string{
	"static/home.html",
	"static/courses.html",
	"static/about.html",
	"static/contact.html",
}

func homePage(w http.ResponseWriter, r *http.Request) {
	// Render the home html page from static folder
	http.ServeFile(w, r, "static/home.html")
}

func coursePage(w http.ResponseWriter, r *http.Request) {
	// Render the course html page
	http.ServeFile(w, r, "static/courses.html")
}

func aboutPage(w http.ResponseWriter, r *http.Request) {
	// Render the about html page
	http.ServeFile(w, r, "static/about.html")
}

func contactPage(w http.ResponseWriter, r *http.Request) {
	// Render the contact html page
	http.ServeFile(w, r, "static/contact.html")
}

func rootPage(w http.ResponseWriter, r *http.Request) {
	// "/" matches every unknown path: redirect only the root, 404 the rest
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/home", http.StatusFound)
}

// healthz is the LIVENESS check: "is this process alive and able to answer HTTP?"
// It deliberately checks nothing else. If it depended on files, a database or any
// other dependency, an outage there would make the kubelet restart every pod in a loop.
func healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("ok\n"))
}

// readyz is the READINESS check: "can this pod serve real user requests right now?"
// It fails (503) while shutting down, or if the page files are missing/unreadable.
// A failure only removes the pod from Service endpoints; it never restarts it.
// When the app gets a database, a connection check belongs here, not in healthz.
func readyz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if shuttingDown.Load() {
		http.Error(w, "shutting down", http.StatusServiceUnavailable)
		return
	}
	for _, f := range requiredFiles {
		if _, err := os.Stat(f); err != nil {
			http.Error(w, "missing "+f, http.StatusServiceUnavailable)
			return
		}
	}
	_, _ = w.Write([]byte("ready\n"))
}

func newMux() *http.ServeMux {
	mux := http.NewServeMux()
	// Shared CSS and images
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))
	mux.HandleFunc("/", rootPage)
	mux.HandleFunc("/home", homePage)
	mux.HandleFunc("/courses", coursePage)
	mux.HandleFunc("/about", aboutPage)
	mux.HandleFunc("/contact", contactPage)
	// Probe endpoints for Kubernetes
	mux.HandleFunc("/healthz", healthz)
	mux.HandleFunc("/readyz", readyz)
	return mux
}

func main() {
	srv := &http.Server{
		Addr:              addr,
		Handler:           newMux(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Kubernetes sends SIGTERM when a pod is deleted, scaled down or replaced in a rollout.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	go func() {
		log.Printf("listening on %s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	<-ctx.Done()
	// Graceful shutdown: report not-ready, wait for endpoint removal, then drain.
	shuttingDown.Store(true)
	log.Printf("SIGTERM received: not ready, draining for %s", drainDelay)
	time.Sleep(drainDelay)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
	log.Print("stopped")
}
