package utils

import (
	"slices"
	"sync"

	"encoding/json"
)

// RingBuffer keeps the newest Size values. It takes room as they come: a list of containers has one
// each, mostly empty.
type RingBuffer[T any] struct {
	Size  int
	data  []T
	start int
	mutex sync.RWMutex
}

func NewRingBuffer[T any](size int) *RingBuffer[T] {
	return &RingBuffer[T]{
		Size: size,
	}
}

func RingBufferFrom[T any](size int, data []T) *RingBuffer[T] {
	if len(data) == 0 {
		return NewRingBuffer[T](size)
	}
	if len(data) > size {
		data = data[len(data)-size:]
	}
	return &RingBuffer[T]{
		Size:  size,
		data:  slices.Clone(data),
		start: 0,
	}
}

func (r *RingBuffer[T]) Push(data T) {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if r.Size <= 0 {
		// A zero (or negative) capacity buffer holds nothing. Bail out before
		// indexing r.data or taking a modulo by r.Size, both of which panic.
		return
	}
	if len(r.data) == r.Size {
		r.data[r.start] = data
		r.start = (r.start + 1) % r.Size
	} else {
		r.data = append(r.data, data)
	}
}

func (r *RingBuffer[T]) Len() int {
	r.mutex.RLock()
	defer r.mutex.RUnlock()
	return len(r.data)
}

func (r *RingBuffer[T]) Clear() {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.data = r.data[:0]
	r.start = 0
}

func (r *RingBuffer[T]) Data() []T {
	r.mutex.RLock()
	defer r.mutex.RUnlock()
	// Keep snapshots independent from storage that Push can overwrite once
	// the read lock is released, including while MarshalJSON reads them.
	data := make([]T, len(r.data))
	n := copy(data, r.data[r.start:])
	copy(data[n:], r.data[:r.start])
	return data
}

func (r *RingBuffer[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(r.Data())
}
