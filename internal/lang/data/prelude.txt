func pI(v int64) string { return strconv.FormatInt(v, 10) + " " }

func pU(v uint64) string { return strconv.FormatUint(v, 10) + " " }

func pB(v bool) string {
	if v {
		return "T "
	}
	return "F "
}

func pS(s string) string { return strconv.Quote(s) + " " }

func pF(v float64) string {
	if v != v {
		return "NaN "
	}
	return strconv.FormatUint(math.Float64bits(v), 16) + " "
}

func pF32(v float32) string {
	if v != v {
		return "NaN "
	}
	return strconv.FormatUint(uint64(math.Float32bits(v)), 16) + " "
}

func pSl(s []int) string {
	o := "[" + strconv.Itoa(len(s)) + "/" + strconv.Itoa(cap(s)) + ":"
	for _, v := range s {
		o += strconv.Itoa(v) + ","
	}
	return o + "]"
}

func show(r any) string {
	switch x := r.(type) {
	case error:
		return "error:" + x.Error()
	case string:
		return "string:" + x
	case int:
		return "int:" + strconv.Itoa(x)
	case nil:
		return "nil"
	}
	return "other"
}

func try(label string, fn func() string) {
	defer func() {
		if r := recover(); r != nil {
			println("@" + label + ": PANIC " + show(r))
		}
	}()
	println("@" + label + ": " + fn())
}
