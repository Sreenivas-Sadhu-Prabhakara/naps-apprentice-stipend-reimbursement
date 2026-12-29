// Command naps-apprentice-stipend-reimbursement keeps, for each apprentice an
// establishment trains under the National Apprenticeship Promotion Scheme, the
// registered contract, each month's attendance and stipend payment with its
// proof, and works out the prescribed minimum stipend, the government share
// paid by DBT to the apprentice and the establishment's own share. For a claim
// month it lists every apprentice whose evidence is incomplete and writes a
// packet in this tool's own working layout.
//
// One binary, standard library only. It serves a small web interface on the
// loopback address and stores everything in one JSON file on this machine. It
// makes no outbound network connection of any kind.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFiles embed.FS

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "address to listen on; loopback only unless you deliberately change it")
	data := flag.String("data", "./naps-apprentice-stipend-reimbursement-data.json", "path to the local data file")
	flag.Parse()
	if err := run(*addr, *data); err != nil {
		log.Fatalf("naps-apprentice-stipend-reimbursement: %v", err)
	}
}

func run(addr, data string) error {
	store, err := OpenStore(data)
	if err != nil {
		return err
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		return fmt.Errorf("could not open the embedded interface: %w", err)
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("could not listen on %s: %w", addr, err)
	}
	server := &http.Server{
		Handler:           NewServer(store, ui, time.Now),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	out := log.New(os.Stdout, "", 0)
	out.Printf("NAPS apprentice stipend manager")
	out.Printf("  open      http://%s", listener.Addr().String())
	out.Printf("  data file %s", store.Path())
	if why := store.Broken(); why != "" {
		out.Printf("  WARNING   the history does not verify (%s); nothing can be added until the backup is restored", why)
	}
	out.Printf("  offline   nothing is sent anywhere; stop with Ctrl-C")
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
