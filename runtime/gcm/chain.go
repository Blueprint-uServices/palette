package gcm

import (
	"context"
	"encoding/binary"
	"math"
	"math/rand"
)

// Chain is the APIs above an invocation in its call chain, as the ids
// APIID gives their names. Generated APIs read it from the args they are
// called with and pass it on, with their own id appended, to every call they
// make, so a transition can depend on who is upstream.
type Chain []uint32

// The chain travels at the front of a call's args: the magic, a uint16 count,
// then the ids. Args without the magic, such as the workload's, carry an empty
// chain.
var chainMagic = [4]byte{'P', 'C', 'H', '1'}

type chainKey struct{}

// APIID is the FNV-1a hash of an API name. Codegen and the runtime agree on it
// without sharing a table.
func APIID(name string) uint32 {
	h := uint32(2166136261)
	for i := 0; i < len(name); i++ {
		h ^= uint32(name[i])
		h *= 16777619
	}
	return h
}

// ReadChain decodes the chain at the front of args.
func ReadChain(args []byte) Chain {
	if len(args) < 6 || [4]byte(args[:4]) != chainMagic {
		return nil
	}
	n := int(binary.LittleEndian.Uint16(args[4:6]))
	if len(args) < 6+4*n {
		return nil
	}
	c := make(Chain, n)
	for i := range c {
		c[i] = binary.LittleEndian.Uint32(args[6+4*i:])
	}
	return c
}

// The class of a request rides at the front of its chain: class 1 is the slow
// regime of one service, in which every API of that service runs slow
// together, class 0 its usual one. A chain with neither is an unclassed
// request, one entering where the fit saw no request reach that service.
var (
	class0ID = APIID("__class0")
	class1ID = APIID("__class1")
)

// EntryChain reads the chain from args, as ReadChain. Args without one are a
// request entering the system: its class is drawn here, 1 with probability
// classP, and rides at the front of the chain to every API the request reaches.
// A negative classP leaves the request unclassed.
func EntryChain(args []byte, classP float64) Chain {
	if c := ReadChain(args); c != nil {
		return c
	}
	if classP < 0 {
		return nil
	}
	if rand.Float64() < classP {
		return Chain{class1ID}
	}
	return Chain{class0ID}
}

// ClassFrom is the class of the request ctx belongs to: 0 or 1, or -1 for an
// unclassed request.
func ClassFrom(ctx context.Context) int {
	if c := ChainFrom(ctx); len(c) > 0 {
		switch c[0] {
		case class0ID:
			return 0
		case class1ID:
			return 1
		}
	}
	return -1
}

func WithChain(ctx context.Context, c Chain) context.Context {
	return context.WithValue(ctx, chainKey{}, c)
}

func ChainFrom(ctx context.Context) Chain {
	c, _ := ctx.Value(chainKey{}).(Chain)
	return c
}

// ChainArgs builds the args of a call: size bytes, the message size the call
// stands for, carrying the caller's chain with the caller itself appended.
// Args grow past size only when the chain does not fit.
func ChainArgs(ctx context.Context, self uint32, size int64) []byte {
	c := ChainFrom(ctx)
	need := 6 + 4*(len(c)+1)
	args := make([]byte, max(int(size), need))
	copy(args, chainMagic[:])
	binary.LittleEndian.PutUint16(args[4:], uint16(len(c)+1))
	for i, id := range c {
		binary.LittleEndian.PutUint32(args[6+4*i:], id)
	}
	binary.LittleEndian.PutUint32(args[6+4*len(c):], self)
	return args
}

// Has is 1 when id is in the chain, else 0, so it can stand in a linear score.
func (c Chain) Has(id uint32) float64 {
	for _, x := range c {
		if x == id {
			return 1
		}
	}
	return 0
}

// SampleSoftmax returns the index drawn with probability softmax(scores),
// given u uniform in [0, 1).
func SampleSoftmax(u float64, scores []float64) int {
	top := math.Inf(-1)
	for _, s := range scores {
		top = math.Max(top, s)
	}
	total := 0.0
	w := make([]float64, len(scores))
	for i, s := range scores {
		w[i] = math.Exp(s - top)
		total += w[i]
	}
	x := u * total
	for i, wi := range w {
		if x < wi {
			return i
		}
		x -= wi
	}
	return len(scores) - 1
}
