// Big Top: a small media server that streams your moflex library to the Clownsec 3DS
// video player. Run it, add your video folders in the page it opens, and press BIG TOP on the 3DS.
package main

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/brainphreak/clownsec-bigtop/internal/glasses"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/brainphreak/clownsec-bigtop/internal/appserver"
	"github.com/brainphreak/clownsec-bigtop/internal/catalog"
	"github.com/brainphreak/clownsec-bigtop/internal/config"
	"github.com/brainphreak/clownsec-bigtop/internal/depth3d"
	"github.com/brainphreak/clownsec-bigtop/internal/discovery"
	"github.com/brainphreak/clownsec-bigtop/internal/library"
	"github.com/brainphreak/clownsec-bigtop/internal/media"
	"github.com/brainphreak/clownsec-bigtop/internal/netaddr"
	"github.com/brainphreak/clownsec-bigtop/internal/poster"
	"github.com/brainphreak/clownsec-bigtop/internal/scan"
	"github.com/brainphreak/clownsec-bigtop/internal/server"
	"github.com/brainphreak/clownsec-bigtop/internal/stream"
	"github.com/brainphreak/clownsec-bigtop/internal/update"
	"github.com/brainphreak/clownsec-bigtop/internal/youtube"
)

var version = "dev" // set at build time: -ldflags "-X main.version=..."

func main() {
	dataFlag := flag.String("data", "", "folder for Big Top's settings, library and posters (default: the user's app-data folder)")
	portFlag := flag.Int("port", 0, "HTTP port (default 32500, or the last one set)")
	noBrowser := flag.Bool("no-browser", false, "don't open the setup page on start")
	replaces := flag.String("replaces", "", "") // set by the updater: the old build to wait for and remove
	console := flag.Bool("console", false, "Windows: show a console window instead of only the tray icon")
	flag.Parse()

	dir, err := config.DataDir(*dataFlag)
	if err != nil {
		fatal("data folder: %v", err)
	}
	setupOutput(dir, *console) // Windows: the log file (a tray app has no console), or -console's window
	fmt.Printf("Big Top %s\n", version)
	cfg, err := config.Load(dir)
	if err != nil {
		fatal("settings: %v", err)
	}
	if *portFlag > 0 {
		cfg.Update(func(c *config.Config) { c.Port = *portFlag })
	}
	store, err := library.OpenStore(dir)
	if err != nil {
		fatal("library: %v", err)
	}
	posters, err := poster.Open(dir)
	if err != nil {
		fatal("posters: %v", err)
	}
	cat := catalog.New(library.Norm)
	if err := cat.Load(dir); err != nil {
		log.Printf("Clownsec catalog not available yet (%v); matching by file name", err)
	}
	ff := media.New(dir)
	snap := cfg.Snapshot()
	ff.SetFastMoflex(snap.UseFast())
	sc := &scan.Scanner{Store: store, Catalog: cat, Posters: posters, Media: ff, DataDir: dir}
	sc.SetTMDB(!snap.TMDBOff, snap.TMDBKey) // missing movie / show info from TMDB
	upd := update.New(version)
	d3 := depth3d.NewEngine(depth3d.NewPackages(dir)) // 2D to 3D: its model loads ahead, in the background
	d3.SetTier(snap.Depth3DTier())
	d3.Preload(snap.Depth3DWebTier()) // the 3DS's depth size, and the browser's
	if snap.Depth3DGaming {
		d3.PreloadGame() // Game mode's own model
	}
	srv := &server.Server{Cfg: cfg, Store: store, Scanner: sc, Posters: posters, Catalog: cat, Version: version,
		Updater: upd, Media: ff, DataDir: dir, Depth3D: d3}
	// the phone apps and the VR player (/app/): live 2D-to-3D streams and conversions, on the same
	// library, scanner, depth models and FFmpeg
	streams := stream.NewManager(filepath.Join(dir, "streams"), func() string { p, _ := ff.Paths(); return p }, d3)
	streams.Prefix = "/app"
	app := &appserver.Server{Cfg: appserver.LoadConfig(dir, snap.Depth3DWebTier()), Media: ff, Pk: d3.Pk, Engine: d3,
		Streams: streams, Store: store, Scanner: sc, Posters: posters}
	app.Jobs = stream.NewJobs(streams, dir, app.Resolve)
	// YouTube videos in the library (yt-dlp downloaded the first time they're wanted)
	yt := &youtube.Tools{Dir: filepath.Join(dir, "youtube"), FFmpeg: func() string { p, _ := ff.Paths(); return p }}
	media.Remote = yt
	app.YouTube = &youtube.Lib{Tools: yt, Store: store, Posters: posters}
	srv.YouTube = app.YouTube
	app.Glasses = glasses.New(dir) // VITURE glasses' head tracking, for the VR page
	app.LiveTiers = srv.AppTiers
	app.AppPick = srv.AppPick
	app.MirrorSound = srv.MirrorSound
	app.MayMirror = srv.MirrorOK
	srv.AppStreamSpeed = app.StreamSpeed
	srv.App = app.Handler()
	// a setup from before every depth model was timed: time them now (the phone apps are offered
	// only those that keep up here), and the apps' stream test run
	if c := cfg.Snapshot(); c.SetupDone && (len(c.Depth3DSpeeds) == 0 || c.AppEyeH == 0) && len(d3.Pk.Status().Models) > 0 {
		go func() { time.Sleep(15 * time.Second); srv.MeasureDepthModels() }()
	}
	srv.Quit = func() { store.Save(); appExit(0) }
	srv.Restart = func(newPath string) error {
		// the new build, with this run's options (and no second browser tab: the page reconnects)
		var args []string
		skip := false
		for _, a := range os.Args[1:] {
			if skip {
				skip = false
				continue
			}
			if a == "-replaces" || a == "--replaces" {
				skip = true
				continue
			}
			if strings.HasPrefix(a, "-replaces=") || strings.HasPrefix(a, "--replaces=") || a == "-no-browser" || a == "--no-browser" {
				continue
			}
			args = append(args, a)
		}
		self, _ := update.Self()
		args = append(args, "-no-browser", "-replaces", self)
		store.Save()
		fmt.Printf("\n  Updating: starting %s ...\n\n", filepath.Base(newPath))
		if err := spawn(newPath, args, dir); err != nil {
			fmt.Printf("  The new version didn't start (%v). This one keeps running.\n\n", err)
			return err
		}
		go func() { time.Sleep(400 * time.Millisecond); appExit(0) }()
		return nil
	}

	port := cfg.Snapshot().Port
	ln, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil && *replaces == "" && alreadyRunning(port) {
		// started again while it runs (easy to do with a tray app): just show it
		if !*noBrowser {
			openBrowser(fmt.Sprintf("http://localhost:%d/", port))
		}
		return
	}
	for i := 0; err != nil && *replaces != "" && i < 40; i++ { // the old build is still letting go
		time.Sleep(500 * time.Millisecond)
		ln, err = net.Listen("tcp", ":"+strconv.Itoa(port))
	}
	if err != nil {
		fatal("port %d is in use -- is Big Top already running? (%v)", port, err)
	}
	if *replaces != "" {
		go update.Cleanup(*replaces)
	}
	go srv.AutoMeasure(90 * time.Second) // Auto encoding: this computer's speed, once per version
	if version != "dev" {
		go upd.Loop(func(st update.Status) {
			log.Printf("Big Top %s is available -- open the setup page to update.", st.Latest)
			trayNotify("Big Top "+st.Latest+" is available", "Right-click the Big Top icon > Update, or open the setup page.")
		})
	}
	go func() {
		err := discovery.Serve(config.DiscoveryPort, func() discovery.Answer {
			c := cfg.Snapshot()
			return discovery.Answer{Service: "clownsec-bigtop", Name: c.Name, ID: c.ID, Port: c.Port, Version: version}
		}, srv.MirrorInput)
		log.Printf("discovery stopped (the 3DS can still connect by address): %v", err)
	}()

	page := fmt.Sprintf("http://localhost:%d/", port)
	// say plainly that it's up: after an update this is a fresh window nobody opened by hand
	fmt.Printf("\n  Big Top %s is running.\n\n", version)
	fmt.Printf("  Setup page:  %s\n", page)
	for _, a := range lanAddrs() {
		if port != config.DefaultPort {
			a += ":" + strconv.Itoa(port)
		}
		fmt.Printf("  On the 3DS:  BIG TOP > Find servers, or enter %s\n", a)
	}
	fmt.Printf("  Data folder: %s\n\n", dir)
	if haveTray && !*console {
		fmt.Println("  Big Top runs in the notification area (by the clock): right-click its icon for the menu.")
	} else {
		fmt.Println("  Keep this window open while you watch. Close it to stop Big Top.")
	}
	fmt.Println()
	setTitle("Big Top " + version + " - running")
	if haveTray {
		go runTray(TrayActions{
			Version:  version,
			OpenPage: func() { openBrowser(page) },
			UpdateLabel: func() (string, bool) {
				st := upd.Status()
				switch {
				case st.State == "downloading" || st.State == "restarting":
					return "Updating to " + st.Latest + "...", false
				case st.Available:
					return "Update to " + st.Latest, true
				}
				return "Check for updates", version != "dev"
			},
			Update: func() {
				if upd.Status().Available {
					if err := srv.StartUpdate(); err != nil {
						trayNotify("The update didn't install", err.Error())
					}
					return
				}
				if err := upd.Check(); err != nil {
					trayNotify("Couldn't check for updates", err.Error())
				} else if st := upd.Status(); st.Available {
					trayNotify("Big Top "+st.Latest+" is available", "Right-click the icon > Update to "+st.Latest+".")
				} else {
					trayNotify("Big Top is up to date", "You have the latest version, "+version+".")
				}
			},
			ShowLog: func() {
				if p := filepath.Join(dir, "bigtop.log"); fileExists(p) {
					openBrowser(p) // opens in the text editor
				} else {
					openBrowser(dir)
				}
			},
			OpenData: func() { openBrowser(dir) },
			Restart: func() {
				self, err := update.Self()
				if err == nil {
					err = srv.Restart(self)
				}
				if err != nil {
					trayNotify("Big Top couldn't restart", err.Error())
				}
			},
			Quit: srv.Quit,
		})
	}

	// look for new and changed files now and every 6 hours: listing a big library on a NAS takes
	// minutes, and adding or editing a library (or its Scan button) scans that one right away
	go func() {
		for {
			sc.Start(false)
			time.Sleep(6 * time.Hour)
		}
	}()
	if !*noBrowser {
		go func() { time.Sleep(500 * time.Millisecond); openBrowser(page) }()
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		store.Save()
		appExit(0)
	}()
	h := srv.Handler()
	// https on the next port: a VR headset's browser only opens WebXR on a secure page
	if cert, err := appserver.Cert(dir, netaddr.Home()); err != nil {
		log.Printf("https: %v (VR needs https; http only)", err)
	} else {
		go func() {
			hs := &http.Server{Addr: fmt.Sprintf(":%d", port+1), Handler: h, ReadHeaderTimeout: 20 * time.Second,
				TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}, ConnContext: server.WithConn}
			if err := hs.ListenAndServeTLS("", ""); err != nil {
				log.Printf("https: %v", err)
			}
		}()
	}
	hs := &http.Server{Handler: h, ReadHeaderTimeout: 20 * time.Second, ConnContext: server.WithConn}
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fatal("server: %v", err)
	}
}

// fatal explains and waits: a Windows tray app shows a message box (it has no window to print
// into); a console would otherwise vanish before it can be read.
func fatal(f string, a ...any) {
	msg := fmt.Sprintf("Big Top can't start: "+f, a...)
	fmt.Fprintln(os.Stderr, "\n"+msg)
	if haveTray && !hasConsoleNow() {
		messageBox("Big Top", msg, true)
	} else if runtime.GOOS == "windows" {
		fmt.Fprintln(os.Stderr, "Press Enter to close.")
		fmt.Scanln()
	}
	appExit(1)
}

// appExit takes the tray icon down first: Windows leaves a dead icon behind otherwise.
func appExit(code int) {
	trayRemove()
	os.Exit(code)
}

// alreadyRunning: is the program holding our port a Big Top?
func alreadyRunning(port int) bool {
	c := &http.Client{Timeout: 2 * time.Second}
	r, err := c.Get(fmt.Sprintf("http://localhost:%d/api/server", port))
	if err != nil {
		return false
	}
	defer r.Body.Close()
	var a struct {
		Service string `json:"service"`
	}
	return json.NewDecoder(r.Body).Decode(&a) == nil && a.Service == "clownsec-bigtop"
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// the addresses a 3DS can be given (the same list the setup page shows)
func lanAddrs() []string {
	return netaddr.Home()
}
