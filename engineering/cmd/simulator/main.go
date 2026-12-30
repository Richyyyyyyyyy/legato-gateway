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
	port := flag.String("port", "", "loopback port (59187, or 59188 with -action)")
	delay := flag.Duration("delay", 0, "synthetic time to first output")
	continuation := flag.Bool("continuation", false, "serve only the stored text example")
	transcript := flag.Bool("transcript", false, "serve only the client-supplied text history example")
	action := flag.Bool("action", false, "serve only the fixed action and matching Chat example")
	flag.Parse()
	if *port == "" {
		*port = "59187"
		if *action {
			*port = "59188"
		}
	}
	handler := examplePeer(*continuation, *transcript, *action)
	if handler != nil {
		if *delay != 0 {
			log.Fatal("choose one text example without a delay")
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

func examplePeer(stored, transcript, action bool) http.Handler {
	switch {
	case stored && transcript || action && (stored || transcript):
		log.Fatal("choose only one text example")
	case action:
		return new(fixture.ActionPeer)
	case transcript:
		return fixture.NewTranscriptPeer()
	case stored:
		return new(fixture.ContinuationPeer)
	}
	return nil
}
