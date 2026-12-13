package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"rentbill/internal/api"
	"rentbill/internal/database"
	"rentbill/internal/gui"
)

const (
	defaultPort   = "8080"
	defaultHost   = "127.0.0.1"
	appName       = "rentbill"
	version       = "1.0.0"
	shutdownGrace = 10 * time.Second
	httpTimeout   = 15 * time.Second
)

var (
	port        string
	host        string
	share       bool
	lan         bool
	allowRemote bool
	token       string
	dbPath      string
	server      bool
	kiosk       bool
	resetPIN    bool
	showVer     bool
)

func init() {
	flag.StringVar(&port, "port", defaultPort, "HTTP server port")
	flag.StringVar(&host, "host", defaultHost, "HTTP server host")
	flag.BoolVar(&share, "share", false, "bind 0.0.0.0 for LAN sharing")
	flag.BoolVar(&lan, "lan", false, "alias for -share")
	flag.BoolVar(&allowRemote, "allow-remote", false, "alias for -share")
	flag.StringVar(&token, "token", "", "app token for API authentication")
	flag.StringVar(&dbPath, "db-path", "", "path to SQLite database file")
	flag.BoolVar(&server, "server", false, "headless server mode, no GUI window")
	flag.BoolVar(&kiosk, "kiosk", false, "launch Chromium in kiosk mode")
	flag.BoolVar(&resetPIN, "reset-pin", false, "reset/disable PIN and exit")
	flag.BoolVar(&showVer, "version", false, "print version and exit")
}

func main() {
	flag.Parse()

	if showVer {
		fmt.Printf("%s version %s\n", appName, version)
		os.Exit(0)
	}

	isRemote := share || lan || allowRemote
	effectiveHost := host
	if isRemote {
		effectiveHost = "0.0.0.0"
	}

	addr := net.JoinHostPort(effectiveHost, port)
	localHost := effectiveHost
	if localHost == "0.0.0.0" || localHost == "::" {
		localHost = "127.0.0.1"
	}
	localAddr := net.JoinHostPort(localHost, port)
	launchURL := buildLaunchURL(localAddr, token, kiosk)

	// Check if an instance is already running on this port (skip if -reset-pin).
	if !resetPIN && tryConnectRunningInstance(localAddr) {
		log.Printf("%s is already running on %s", appName, localAddr)
		if !server {
			gui.LaunchWindow(launchURL, kiosk)
		}
		os.Exit(0)
	}

	dsn := resolveDBPath(dbPath)
	db, err := database.InitDB(dsn)
	if err != nil {
		log.Fatalf("failed to initialize database: %v", err)
	}

	if resetPIN {
		if err := database.DisablePIN(db); err != nil {
			_ = db.Close()
			log.Fatalf("failed to reset PIN: %v", err)
		}
		_ = db.Close()
		fmt.Println("PIN disabled successfully")
		os.Exit(0)
	}

	srv := api.NewServer(db)
	defer func() {
		if activeDB := srv.GetDB(); activeDB != nil {
			_ = activeDB.Close()
		}
	}()
	srv.SetDBInfo(dsn, dbPath != "" || os.Getenv("RENTBILL_DB_PATH") != "")
	srv.SetStaticFS(getPublicFS())
	srv.SetLocalAppToken(token)
	if isRemote {
		srv.SetAllowRemote(true)
	}
	var lanURLs []string
	if isRemote {
		lanURLs = detectLANURLs(port)
	}
	srv.SetNetworkInfo(effectiveHost, port, lanURLs)

	mux := http.NewServeMux()
	api.RegisterRoutes(srv, mux)

	handler := api.SecurityMiddleware(mux, effectiveHost, isRemote)

	httpServer := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: httpTimeout,
		ReadTimeout:       httpTimeout,
		WriteTimeout:      httpTimeout,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("%s v%s listening on http://%s", appName, version, localAddr)
		for _, u := range lanURLs {
			log.Printf("LAN access: %s", u)
		}
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP server error: %v", err)
		}
	}()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	if !server {
		gui.LaunchWindow(launchURL, kiosk)
	}

	<-sigChan
	log.Println("shutting down...")

	ctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()

	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("server shutdown error: %v", err)
	}

	log.Println("rentbill stopped")
}

func buildLaunchURL(addr, appToken string, isKiosk bool) string {
	u := "http://" + addr
	sep := "?"
	if isKiosk {
		u += sep + "kiosk=1"
		sep = "&"
	}
	if appToken != "" {
		u += sep + "token=" + appToken
	}
	return u
}

func detectLANURLs(port string) []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var urls []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP.To4()
			if ip == nil || ip.IsLoopback() {
				continue
			}
			urls = append(urls, "http://"+net.JoinHostPort(ip.String(), port))
		}
	}
	return urls
}

func tryConnectRunningInstance(addr string) bool {
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func resolveDBPath(dbPath string) string {
	if dbPath != "" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err == nil {
			return dbPath
		}
		return dbPath
	}

	if envPath := os.Getenv("RENTBILL_DB_PATH"); envPath != "" {
		if err := os.MkdirAll(filepath.Dir(envPath), 0o755); err == nil {
			return envPath
		}
		return envPath
	}

	if savedPath := database.ReadSavedDBPath(); savedPath != "" {
		if err := os.MkdirAll(filepath.Dir(savedPath), 0o755); err == nil {
			return savedPath
		}
	}

	return defaultUserDBPath()
}

func defaultUserDBPath() string {
	p := database.DefaultDBPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
		return p
	}
	localPath := filepath.Join("data", appName+".db")
	if err := os.MkdirAll("data", 0o755); err == nil {
		return localPath
	}
	return appName + ".db"
}
