package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// memStore is the in-memory stand-in for the CMS Redis. The engines' status
// writer (llumlet) overwrites one key per instance; the scheduler's CMS client
// reads every key on its pull. Only the operations the CMS read client uses do
// anything; the others satisfy redis.RedisClient and fail loudly if reached.
//
// Keys are listed in sorted order so the CMS client's instance list, and with
// it the order in which statuses are refreshed, is the same on every run.
type memStore struct {
	data map[string][]byte
}

func newMemStore() *memStore { return &memStore{data: map[string][]byte{}} }

func (m *memStore) put(key string, value []byte) {
	m.data[key] = append([]byte(nil), value...)
}

func (m *memStore) Set(_ context.Context, key string, value interface{}, _ time.Duration) error {
	switch v := value.(type) {
	case []byte:
		m.put(key, v)
	case string:
		m.put(key, []byte(v))
	default:
		return fmt.Errorf("memStore.Set: unsupported value type %T", value)
	}
	return nil
}

func (m *memStore) Get(_ context.Context, key string) (string, error) {
	v, ok := m.data[key]
	if !ok {
		return "", fmt.Errorf("key %q not found", key)
	}
	return string(v), nil
}

func (m *memStore) GetBytes(_ context.Context, key string) ([]byte, error) {
	v, ok := m.data[key]
	if !ok {
		return nil, fmt.Errorf("key %q not found", key)
	}
	return v, nil
}

func (m *memStore) MGetBytes(_ context.Context, keys []string) ([][]byte, error) {
	out := make([][]byte, len(keys))
	for i, k := range keys {
		if v, ok := m.data[k]; ok {
			out[i] = v
		}
	}
	return out, nil
}

func (m *memStore) GetKeysByPrefix(_ context.Context, prefix string) ([]string, error) {
	keys := make([]string, 0)
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys, nil
}

func (m *memStore) Del(_ context.Context, keys ...string) error {
	for _, k := range keys {
		delete(m.data, k)
	}
	return nil
}

var errUnused = fmt.Errorf("memStore: operation not used by the CMS read client")

func (m *memStore) HSet(context.Context, string, map[string]string) error { return errUnused }
func (m *memStore) HGet(context.Context, string, ...string) (map[string]string, error) {
	return nil, errUnused
}
func (m *memStore) HGetAll(context.Context, string) (map[string]string, error) {
	return nil, errUnused
}
func (m *memStore) SAdd(context.Context, string, ...any) error           { return errUnused }
func (m *memStore) SMembers(context.Context, string) ([]string, error)   { return nil, errUnused }
func (m *memStore) SRem(context.Context, string, ...any) error           { return errUnused }
func (m *memStore) SIsMember(context.Context, string, any) (bool, error) { return false, errUnused }
func (m *memStore) SRandMember(context.Context, string, int64) ([]string, error) {
	return nil, errUnused
}
func (m *memStore) SetNX(context.Context, string, string, time.Duration) (bool, error) {
	return false, errUnused
}
func (m *memStore) Eval(context.Context, string, []string, ...any) (any, error) {
	return nil, errUnused
}
