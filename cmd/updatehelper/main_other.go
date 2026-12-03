//go:build !windows

package main

import "fmt"

func main() {
	fmt.Println("Agent Hub update helper is supported only on Windows.")
}
