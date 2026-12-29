package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/linode/linodego/v3"

	"github.com/linode/ci-common/testing/fakes/fakelinode"
)

const (
	readHeaderTimeout = 5 * time.Second
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	flag.Parse()

	api := fakelinode.NewAPI()
	_, err := api.Inject(linodego.Region{
		Status: "ok",
		Capabilities: []string{
			string(linodego.CapabilityLinodes),
			string(linodego.CapabilityBlockStorageEncryption),
		},
	})
	if err != nil {
		log.Fatal(err)
	}

	server := &http.Server{
		Addr:              *addr,
		Handler:           api.NewHandler(),
		ReadHeaderTimeout: readHeaderTimeout,
	}

	listener, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("fake Linode API listening on %s", listener.Addr())
	log.Fatal(server.Serve(listener))
}
