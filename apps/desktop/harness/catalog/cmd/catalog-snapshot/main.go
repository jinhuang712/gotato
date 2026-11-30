// Command catalog-snapshot writes the trimmed catalog the program embeds,
// gzipped. It
// reads the open catalog from a file, or fetches it, keeps what a Run needs,
// and writes it to the path given. scripts/desktop-catalog.sh runs it.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/jinhuang712/gotato/apps/desktop/harness/catalog"
)

// snapshotMode is the permission of the written snapshot: readable by all,
// as a file of the repository is.
const snapshotMode = 0o644

func main() {
	from := flag.String("from", "", "a copy of the open catalog to read; empty fetches "+catalog.SourceURL)
	out := flag.String("out", "", "the file to write")
	flag.Parse()
	if err := run(*from, *out); err != nil {
		fmt.Fprintln(os.Stderr, "catalog-snapshot:", err)
		os.Exit(1)
	}
}

// run writes the trimmed catalog of from, or of the source, to out.
func run(from, out string) error {
	if out == "" {
		return errors.New("no -out given")
	}
	var c catalog.Catalog
	var err error
	if from == "" {
		c, err = catalog.NewStore(catalog.StoreConfig{}).Refresh(context.Background())
	} else {
		var raw []byte
		raw, err = os.ReadFile(from)
		if err == nil {
			c, err = catalog.FromModelsDev(raw)
		}
	}
	if err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	models := 0
	for _, p := range c.Providers {
		models += len(p.Models)
	}
	var packed bytes.Buffer
	writer, err := gzip.NewWriterLevel(&packed, gzip.BestCompression)
	if err != nil {
		return err
	}
	_, err = writer.Write(raw)
	if err = errors.Join(err, writer.Close()); err != nil {
		return err
	}
	fmt.Printf("%d providers, %d models, %d bytes, %d gzipped\n", len(c.Providers), models, len(raw), packed.Len())
	return os.WriteFile(out, packed.Bytes(), snapshotMode)
}
