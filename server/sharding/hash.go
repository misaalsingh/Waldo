package sharding

import "hash/fnv"

// ShardFor returns the shard index [0, numShards) for a given key value
// using FNV-1a hashing.
func ShardFor(key string, numShards int) int {
	h := fnv.New32a()
	h.Write([]byte(key))
	return int(h.Sum32()) % numShards
}
