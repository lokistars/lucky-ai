package server

func replaceModelField(body []byte, newModel string) []byte {
	i := skipJSONWS(body, 0)
	if i >= len(body) || body[i] != '{' {
		return body
	}
	i++
	for {
		i = skipJSONWS(body, i)
		if i >= len(body) || body[i] == '}' {
			return body
		}
		if body[i] != '"' {
			return body
		}
		keyStart := i
		i = skipJSONString(body, i)
		if i >= len(body) {
			return body
		}
		key := body[keyStart+1 : i-1]
		i = skipJSONWS(body, i)
		if i >= len(body) || body[i] != ':' {
			return body
		}
		i = skipJSONWS(body, i+1)
		if i >= len(body) {
			return body
		}
		if string(key) == "model" && body[i] == '"' {
			valStart := i
			i = skipJSONString(body, i)
			if string(body[valStart+1:i-1]) == newModel {
				return body
			}
			out := make([]byte, 0, len(body)+len(newModel))
			out = append(out, body[:valStart]...)
			out = append(out, '"')
			out = append(out, newModel...)
			out = append(out, '"')
			out = append(out, body[i:]...)
			return out
		}
		i = skipJSONValue(body, i)
		i = skipJSONWS(body, i)
		if i < len(body) && body[i] == ',' {
			i++
		}
	}
}

func skipJSONWS(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	return i
}

func skipJSONString(b []byte, i int) int {
	i++
	for i < len(b) {
		switch b[i] {
		case '\\':
			i += 2
		case '"':
			return i + 1
		default:
			i++
		}
	}
	return i
}

func skipJSONValue(b []byte, i int) int {
	if i >= len(b) {
		return i
	}
	switch b[i] {
	case '"':
		return skipJSONString(b, i)
	case '{', '[':
		depth := 0
		inStr := false
		esc := false
		for ; i < len(b); i++ {
			c := b[i]
			if inStr {
				if esc {
					esc = false
				} else if c == '\\' {
					esc = true
				} else if c == '"' {
					inStr = false
				}
				continue
			}
			switch c {
			case '"':
				inStr = true
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 0 {
					return i + 1
				}
			}
		}
		return i
	default:
		for i < len(b) && b[i] != ',' && b[i] != '}' && b[i] != ']' && b[i] != ' ' && b[i] != '\t' && b[i] != '\n' && b[i] != '\r' {
			i++
		}
		return i
	}
}
