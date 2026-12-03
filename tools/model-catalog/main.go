// Command model-catalog downloads the public model catalog and writes the
// trimmed snapshot the server embeds for model limits.
package main

import (
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/grmrgecko/karakuri/pkg/integrations/ai"
)

func main() {
	source := flag.String("url", ai.DefaultModelCatalogURL, "catalog URL")
	out := flag.String("out", "pkg/integrations/ai/catalog_snapshot.json.gz", "snapshot path")
	flag.Parse()
	if err := run(*source, *out); err != nil {
		fmt.Fprintln(os.Stderr, "model-catalog:", err)
		os.Exit(1)
	}
}

// run downloads the catalog and replaces the snapshot file.
func run(source, out string) error {
	client := &http.Client{Timeout: time.Minute}
	resp, err := client.Get(source)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("catalog request returned %s", resp.Status)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	f, err := os.Create(out + ".tmp")
	if err != nil {
		return err
	}
	if err := ai.WriteCatalogSnapshot(f, raw, time.Now()); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(out+".tmp", out)
}
