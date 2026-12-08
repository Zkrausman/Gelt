package macro

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestReadRegimeMatrix_MissingFile(t *testing.T) {
	matrix, err := ReadRegimeMatrix("non_existent_file.json")
	if err != nil {
		t.Fatalf("Expected no error for missing file, got %v", err)
	}
	if matrix.Score != 50.0 {
		t.Errorf("Expected Score 50.0 for missing file, got %f", matrix.Score)
	}
	if matrix.MarketSentiment != 50.0 {
		t.Errorf("Expected MarketSentiment 50.0 for missing file, got %f", matrix.MarketSentiment)
	}
}

func TestReadRegimeMatrix_Concurrency(t *testing.T) {
	matrixPath := filepath.Join(t.TempDir(), "regime_matrix.json")

	initialMatrix := RegimeMatrix{
		Score:           75.0,
		MarketSentiment: 80.0,
	}
	data, err := json.Marshal(initialMatrix)
	if err != nil {
		t.Fatalf("Failed to marshal initial regime matrix: %v", err)
	}
	if err := os.WriteFile(matrixPath, data, 0600); err != nil {
		t.Fatalf("Failed to write initial regime matrix: %v", err)
	}

	var wg sync.WaitGroup
	readersCount := 10
	wg.Add(readersCount + 1) // 10 readers + 1 writer

	// Writer
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			MatrixMutex.Lock()
			newMatrix := RegimeMatrix{
				Score:           float64(i),
				MarketSentiment: float64(i),
			}
			newData, err := json.Marshal(newMatrix)
			if err != nil {
				MatrixMutex.Unlock()
				t.Errorf("Failed to marshal concurrent regime matrix: %v", err)
				return
			}
			if err := os.WriteFile(matrixPath, newData, 0600); err != nil {
				MatrixMutex.Unlock()
				t.Errorf("Failed to write concurrent regime matrix: %v", err)
				return
			}
			MatrixMutex.Unlock()
		}
	}()

	// Readers
	for i := 0; i < readersCount; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				_, err := ReadRegimeMatrix(matrixPath)
				if err != nil {
					// We might occasionally catch it mid-write if OS locking isn't atomic
					// But ReadRegimeMatrix has RLock, while writer has Lock on MatrixMutex
					// So it should be safe.
					t.Errorf("Reader error: %v", err)
				}
			}
		}()
	}

	wg.Wait()
}
