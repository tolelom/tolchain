// Command backup exports world state from a stopped node's LevelDB (or a copy
// of it) to JSON. The database is opened read-only.
//
// Usage:
//
//	go run ./cmd/backup -data-dir ./data/chain -output backup.json
package main

import (
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/syndtr/goleveldb/leveldb"
	"github.com/syndtr/goleveldb/leveldb/opt"
	"github.com/syndtr/goleveldb/leveldb/util"
	"github.com/tolelom/tolchain/storage"
)

type stateEntry struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

type backup struct {
	BlockHeight int64        `json:"block_height"`
	BlockHash   string       `json:"block_hash"`
	ChainTip    string       `json:"chain_tip"`
	State       []stateEntry `json:"state"`
	Blocks      int          `json:"blocks_count"`
	Indexes     int          `json:"indexes_count"`
}

func main() {
	dataDir := flag.String("data-dir", "./data/chain", "LevelDB data directory")
	output := flag.String("output", "backup.json", "Output file path")
	flag.Parse()

	b, err := export(*dataDir, *output)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to %v\n", err)
		os.Exit(1)
	}
	b.printSummary(*output)
}

func export(dataDir, output string) (*backup, error) {
	db, err := leveldb.OpenFile(dataDir, &opt.Options{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = db.Close() }()

	b := readBackup(db)
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal backup: %w", err)
	}
	// 0600: the export holds every account's state.
	if err := os.WriteFile(output, data, 0600); err != nil {
		return nil, fmt.Errorf("write output: %w", err)
	}
	return b, nil
}

func readBackup(db *leveldb.DB) *backup {
	b := &backup{
		Blocks:  countKeys(db, storage.BlockKeyPrefix),
		Indexes: countKeys(db, "idx:"),
	}
	b.readTip(db)
	for _, prefix := range storage.StatePrefixes() {
		entries, err := readEntries(db, prefix)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: iterator error for prefix %q: %v\n", prefix, err)
		}
		b.State = append(b.State, entries...)
	}
	return b
}

// readTip leaves the block fields empty when the tip or its block is missing.
func (b *backup) readTip(db *leveldb.DB) {
	tip, err := db.Get([]byte(storage.ChainTipKey), nil)
	if err != nil || len(tip) == 0 {
		return
	}
	b.ChainTip = string(tip)

	data, err := db.Get([]byte(storage.BlockKeyPrefix+b.ChainTip), nil)
	if err != nil {
		return
	}
	var block struct {
		Hash   string `json:"hash"`
		Header struct {
			Height int64 `json:"height"`
		} `json:"header"`
	}
	if json.Unmarshal(data, &block) == nil {
		b.BlockHeight = block.Header.Height
		b.BlockHash = block.Hash
	}
}

func readEntries(db *leveldb.DB, prefix string) ([]stateEntry, error) {
	iter := db.NewIterator(util.BytesPrefix([]byte(prefix)), nil)
	defer iter.Release()

	var entries []stateEntry
	for iter.Next() {
		entries = append(entries, stateEntry{Key: string(iter.Key()), Value: jsonValue(iter.Value())})
	}
	return entries, iter.Error()
}

// jsonValue copies value, which the iterator reuses. Values that are not JSON
// become a hex string.
func jsonValue(value []byte) json.RawMessage {
	if json.Valid(value) {
		return append(json.RawMessage(nil), value...)
	}
	return json.RawMessage(fmt.Sprintf("%q", hex.EncodeToString(value)))
}

func countKeys(db *leveldb.DB, prefix string) int {
	iter := db.NewIterator(util.BytesPrefix([]byte(prefix)), nil)
	defer iter.Release()

	count := 0
	for iter.Next() {
		count++
	}
	return count
}

func (b *backup) printSummary(output string) {
	fmt.Printf("Backup complete:\n")
	fmt.Printf("  Block height: %d\n", b.BlockHeight)
	fmt.Printf("  Block hash:   %s\n", b.BlockHash)
	fmt.Printf("  State entries: %d\n", len(b.State))
	fmt.Printf("  Blocks: %d\n", b.Blocks)
	fmt.Printf("  Index entries: %d\n", b.Indexes)
	fmt.Printf("  Output: %s\n", output)
}
