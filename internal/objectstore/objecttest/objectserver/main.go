// Command objectserver runs the in-memory R2 fake for desktop captures and
// manual checks. It prints the API and edge URLs as JSON, serves until its
// standard input closes, and never stores anything on disk.
//
//	objectserver -credential <value> blobs site
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/whynpc9/CtxFerry/internal/objectstore"
	"github.com/whynpc9/CtxFerry/internal/objectstore/objecttest"
)

func main() {
	credential := flag.String("credential", "", "access key ID and secret access key the server accepts")
	public := flag.Bool("public", false, "serve the site bucket to anonymous requests instead of redirecting to a login")
	flag.Parse()
	if flag.NArg() != 2 || *credential == "" {
		fmt.Fprintln(os.Stderr, "usage: objectserver -credential <value> [-public] <blob-bucket> <site-bucket>")
		os.Exit(2)
	}
	srv := objecttest.New(flag.Arg(0), flag.Arg(1))
	defer srv.Close()
	srv.Credentials = objectstore.Credentials{AccessKeyID: *credential, SecretAccessKey: *credential}
	srv.EdgeBucket, srv.EdgeProtected = flag.Arg(1), !*public
	json.NewEncoder(os.Stdout).Encode(map[string]string{"api": srv.API.URL, "edge": srv.Edge.URL + "/"})
	io.Copy(io.Discard, os.Stdin)
}
