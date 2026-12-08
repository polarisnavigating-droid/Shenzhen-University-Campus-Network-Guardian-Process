package daemon

import "math/rand"

// defaultRand 是默认随机源。
//
// 用全局 rand 的顶层函数而非 rand.New(rand.NewSource(...)):
// 后者需要互斥保护,前者自带全局锁,且 Go 1.20+ 自动随机播种。
// 这里不需要可重现的种子 —— 抖动的目的正是让各实例错开。
func defaultRand() float64 { return rand.Float64() }
