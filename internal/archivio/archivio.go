// Package archivio salva su un file JSON (leggibile solo dal programma) i dati persistenti.
package archivio

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// File è un valore T protetto da mutex e salvato in modo atomico.
type File[T any] struct {
	mu       sync.RWMutex
	percorso string
	dati     T
}

// Apri carica il file; se non esiste parte dal valore zero.
// Un file danneggiato è un errore: non viene mai sovrascritto in silenzio.
func Apri[T any](percorso string) (*File[T], error) {
	f := &File[T]{percorso: percorso}
	b, err := os.ReadFile(percorso)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	return f, json.Unmarshal(b, &f.dati)
}

// Leggi esegue fn in sola lettura: fn non deve conservare riferimenti ai dati.
func (f *File[T]) Leggi(fn func(*T)) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	fn(&f.dati)
}

// Modifica esegue fn e, se non dà errore, salva. In caso di errore ripristina i dati precedenti.
func (f *File[T]) Modifica(fn func(*T) error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	prima, err := json.Marshal(f.dati)
	if err != nil {
		return err
	}
	ripristina := func() {
		var v T
		if json.Unmarshal(prima, &v) == nil {
			f.dati = v
		}
	}
	if err := fn(&f.dati); err != nil {
		ripristina()
		return err
	}
	dopo, err := json.MarshalIndent(f.dati, "", "  ")
	if err == nil {
		err = scrivi(f.percorso, dopo)
	}
	if err != nil {
		ripristina()
	}
	return err
}

func scrivi(percorso string, b []byte) error {
	t, err := os.CreateTemp(filepath.Dir(percorso), ".tmp-*") // creato con permessi 0600
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(b)
	if err == nil {
		err = t.Sync()
	}
	if e := t.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(t.Name(), percorso)
}
