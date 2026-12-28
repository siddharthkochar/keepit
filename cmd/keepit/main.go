// Command keepit is the KeepIt server: one program with the web screens inside.
//
// Configuration, all through the environment:
//
//	KEEPIT_DATA        folder for the items, on the big drive (default ./data).
//	                   A marker file in it shows that the drive is mounted.
//	KEEPIT_CONFIG      folder for databases, settings, search files and tool
//	                   updates, best on the system disk (default ./config).
//	KEEPIT_ADDR        address to listen on (default :8080).
//	KEEPIT_PUBLIC_URL  the address users open, such as https://keepit.example.com;
//	                   used in invite links, and makes cookies HTTPS only when
//	                   it starts with https.
//
// yt-dlp, gallery-dl, ffmpeg, ffprobe, rg, fd, fzf and a python3 with
// trafilatura must be on the PATH.
//
// "keepit import-karakeep <copy of db.db> <assets folder> <user>" copies the
// bookmarks of a Karakeep installation; stop the server first.
//
// "keepit plugin <name>" runs one of the built-in plugins; the server starts
// those itself.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"keepit/internal/app"
	"keepit/internal/plugins/builtin"
)

const version = "0.1.0"

func setting(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func main() {
	if len(os.Args) == 3 && os.Args[1] == "plugin" {
		os.Exit(builtin.Run(os.Args[2], os.Stdin, os.Stdout, os.Stderr))
	}
	if len(os.Args) == 5 && os.Args[1] == "import-karakeep" {
		if err := importKarakeep(os.Args[2], os.Args[3], os.Args[4]); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := serve(); err != nil {
		log.Fatal(err)
	}
}

func open() (*app.App, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return app.New(app.Config{
		Data:      setting("KEEPIT_DATA", "data"),
		Config:    setting("KEEPIT_CONFIG", "config"),
		PublicURL: os.Getenv("KEEPIT_PUBLIC_URL"),
		Version:   version,
		Self:      self,
	})
}

func importKarakeep(database, assets, user string) error {
	a, err := open()
	if err != nil {
		return err
	}
	defer a.Close()
	if err := a.Start(); err != nil {
		return err
	}
	done, err := a.ImportKarakeep(context.Background(), database, assets, user)
	log.Printf("%d items and %d files copied, %d items were there already", done.Items, done.Files, done.Skipped)
	return err
}

func serve() error {
	// A small computer: give memory back readily. GOMEMLIMIT still overrides.
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}
	for _, tool := range []string{"yt-dlp", "gallery-dl", "ffmpeg", "ffprobe", "rg", "fzf", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			log.Printf("warning: %s is not installed; some things will not work", tool)
		}
	}
	a, err := open()
	if err != nil {
		return err
	}
	defer a.Close()
	if err := a.Start(); err != nil {
		return err
	}
	a.UpdateDownloaders()

	server := &http.Server{
		Addr:              setting("KEEPIT_ADDR", ":8080"),
		Handler:           a.Handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       2 * time.Minute,
		IdleTimeout:       2 * time.Minute,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Printf("KeepIt %s listening on %s", version, server.Addr)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	a.Disconnect()
	deadline, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(deadline); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}
