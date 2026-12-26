// Command simulator serves two fictional connectors on a loopback address.
package main

import (
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/Richyyyyyyyyy/legato-gateway/engineering/fixture"
)

func main() {
	port := flag.String("port", "59187", "loopback port")
	delay := flag.Duration("delay", 0, "synthetic time to first output")
	flag.Parse()
	peer := &fixture.Peer{Alpha: os.Getenv("LEGATO_UPSTREAM_ALPHA"), Beta: os.Getenv("LEGATO_UPSTREAM_BETA"), Delay: *delay}
	if peer.Alpha == "" || peer.Beta == "" {
		log.Fatal("set LEGATO_UPSTREAM_ALPHA and LEGATO_UPSTREAM_BETA to synthetic values")
	}
	srv := &http.Server{Addr: net.JoinHostPort("127.0.0.1", *port), Handler: peer, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 2 * time.Minute}
	log.Printf("synthetic peer listening on %s", srv.Addr)
	log.Fatal(srv.ListenAndServe())
}
