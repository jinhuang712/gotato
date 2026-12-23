// Command catalog-snapshot writes the trimmed catalog the program embeds,
// gzipped. It reads the open catalog from a file, or fetches it, keeps what a
// Run needs, and writes it to the path given. scripts/desktop-catalog.sh runs
// it.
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

	"github.com/jinhuang712/gotato/models/catalog"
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

// run writes the trimmed catalog of from, or of the source, to out, and says
// what it wrote.
func run(from, out string) error {
	if out == "" {
		return errors.New("no -out given")
	}
	c, err := load(from)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	packed, err := pack(raw)
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, packed, snapshotMode); err != nil {
		return err
	}
	models := 0
	for _, p := range c.Providers {
		models += len(p.Models)
	}
	fmt.Printf("%d providers, %d models, %d bytes, %d gzipped\n", len(c.Providers), models, len(raw), len(packed))
	return nil
}

// load is the trimmed catalog of the copy at from, or of the source when from
// is empty.
func load(from string) (catalog.Catalog, error) {
	if from == "" {
		return catalog.NewStore(catalog.StoreConfig{}).Refresh(context.Background())
	}
	raw, err := os.ReadFile(from)
	if err != nil {
		return catalog.Catalog{}, err
	}
	return catalog.FromModelsDev(raw)
}

// pack is raw gzipped, as small as it gets.
func pack(raw []byte) ([]byte, error) {
	var packed bytes.Buffer
	writer, err := gzip.NewWriterLevel(&packed, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	_, err = writer.Write(raw)
	if err := errors.Join(err, writer.Close()); err != nil {
		return nil, err
	}
	return packed.Bytes(), nil
}
