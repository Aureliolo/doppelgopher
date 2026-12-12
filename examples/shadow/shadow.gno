package shadow

func Pick(n int) int {
	switch v := n; v {
	case 1:
		v := 99
		_ = v
		fallthrough
	case 2:
		return v
	}
	return 0
}
