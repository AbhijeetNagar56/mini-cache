package main

import (
	"errors"
	"sync"
	"time"
)

var (
	ErrKeyNotFound     = errors.New("key not found")
	ErrInvalidCapacity = errors.New("capacity must be greater than zero")
)

type node struct {
	key       string
	value     string
	expiresAt time.Time
	prev      *node
	next      *node
}

func (n *node) expired(now time.Time) bool {
	return !n.expiresAt.IsZero() && now.After(n.expiresAt)
}

type LRUCache struct {
	mu       sync.Mutex
	capacity int
	items    map[string]*node
	head     *node
	tail     *node
}

func NewLRUCache(capacity int) (*LRUCache, error) {
	if capacity <= 0 {
		return nil, ErrInvalidCapacity
	}

	head, tail := &node{}, &node{}
	head.next = tail
	tail.prev = head

	return &LRUCache{
		capacity: capacity,
		items:    make(map[string]*node, capacity),
		head:     head,
		tail:     tail,
	}, nil
}

func (c *LRUCache) Set(key, value string, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	expiresAt := time.Time{}
	if ttl > 0 {
		expiresAt = time.Now().Add(ttl)
	}

	if n, ok := c.items[key]; ok {
		n.value = value
		n.expiresAt = expiresAt
		c.moveToFront(n)
		return
	}

	if len(c.items) >= c.capacity {
		c.evictLeastRecent()
	}

	n := &node{key: key, value: value, expiresAt: expiresAt}
	c.items[key] = n
	c.pushFront(n)
}

func (c *LRUCache) Get(key string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	n, ok := c.items[key]
	if !ok {
		return "", ErrKeyNotFound
	}

	if n.expired(time.Now()) {
		c.removeNode(n)
		return "", ErrKeyNotFound
	}

	c.moveToFront(n)
	return n.value, nil
}

func (c *LRUCache) Delete(key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	n, ok := c.items[key]
	if !ok {
		return ErrKeyNotFound
	}

	c.removeNode(n)
	return nil
}

func (c *LRUCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return len(c.items)
}

func (c *LRUCache) pushFront(n *node) {
	n.prev = c.head
	n.next = c.head.next
	c.head.next.prev = n
	c.head.next = n
}

func (c *LRUCache) unlink(n *node) {
	n.prev.next = n.next
	n.next.prev = n.prev
	n.prev, n.next = nil, nil
}

func (c *LRUCache) moveToFront(n *node) {
	c.unlink(n)
	c.pushFront(n)
}

func (c *LRUCache) removeNode(n *node) {
	c.unlink(n)
	delete(c.items, n.key)
}

func (c *LRUCache) evictLeastRecent() {
	if lru := c.tail.prev; lru != c.head {
		c.removeNode(lru)
	}
}
