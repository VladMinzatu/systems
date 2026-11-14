package main

import (
	"fmt"
	"math"
	"simd"
)

func main() {
	fmt.Printf("emulated = %v lanes = %v\n", simd.Emulated(), simd.VectorBitSize()/32) // because we will use float32

	a := []float32{1.0, 0.2, 0.35, 0.4, 0.55}
	b := []float32{0.1, 0.25, 0.3, 0.45, 0.5}
	fmt.Printf("Cosine similarity: %v\n", cosine(a, b))
	fmt.Printf("Cosine similarity (SIMD): %v\n", cosineSIMD(a, b))
}

func cosine(a, b []float32) float32 {
	if len(a) != len(b) {
		panic("vectors must be of the same length")
	}

	var dotProduct float32
	var normA float32
	var normB float32

	for i := range a {
		dotProduct += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}

	normA = float32(math.Sqrt(float64(normA)))
	normB = float32(math.Sqrt(float64(normB)))

	if normA == 0 || normB == 0 {
		return 0
	}

	return dotProduct / (normA * normB)
}

func cosineSIMD(a, b []float32) float32 {
	if len(a) != len(b) {
		panic("vectors must be of the same length")
	}

	var dotProduct, normA, normB simd.Float32s
	lanes := simd.VectorBitSize() / 32

	i := 0
	for ; i+lanes <= len(a); i += lanes {
		vecA := simd.LoadFloat32s(a[i : i+lanes])
		vecB := simd.LoadFloat32s(b[i : i+lanes])
		dotProduct = vecA.MulAdd(vecB, dotProduct)
		normA = vecA.MulAdd(vecA, normA)
		normB = vecB.MulAdd(vecB, normB)
	}

	if i < len(a) {
		vecA, _ := simd.LoadFloat32sPart(a[i:])
		vecB, _ := simd.LoadFloat32sPart(b[i:])
		dotProduct = vecA.MulAdd(vecB, dotProduct)
		normA = vecA.MulAdd(vecA, normA)
		normB = vecB.MulAdd(vecB, normB)
	}

	nA := float32(math.Sqrt(float64(sum(normA))))
	nB := float32(math.Sqrt(float64(sum(normB))))

	if nA == 0 || nB == 0 {
		return 0
	}

	return sum(dotProduct) / (nA * nB)
}

func sum(v simd.Float32s) float32 {
	var result float32
	buf := make([]float32, v.Len())
	v.Store(buf)
	for _, x := range buf {
		result += x
	}
	return result
}
