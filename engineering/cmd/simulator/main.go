// Command simulator serves an isolated synthetic peer on a loopback address.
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
	continuation := flag.Bool("continuation", false, "serve only the stored text example")
	transcript := flag.Bool("transcript", false, "serve only the client-supplied text history example")
	flag.Parse()
	var handler http.Handler
	if *continuation || *transcript {
		if *delay != 0 || *continuation && *transcript {
			log.Fatal("choose one text example without a delay")
		}
		if *transcript {
			handler = fixture.NewTranscriptPeer()
		} else {
			handler = new(fixture.ContinuationPeer)
		}
	} else {
		peer := &fixture.Peer{Alpha: os.Getenv("LEGATO_UPSTREAM_ALPHA"), Beta: os.Getenv("LEGATO_UPSTREAM_BETA"), Delay: *delay}
		if peer.Alpha == "" || peer.Beta == "" {
			log.Fatal("set LEGATO_UPSTREAM_ALPHA and LEGATO_UPSTREAM_BETA to synthetic values")
		}
		handler = peer
	}
	srv := &http.Server{Addr: net.JoinHostPort("127.0.0.1", *port), Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 2 * time.Minute}
	listener, err := net.Listen("tcp4", srv.Addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("synthetic peer listening on %s", listener.Addr())
	log.Fatal(srv.Serve(listener))
}
