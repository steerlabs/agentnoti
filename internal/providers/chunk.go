package providers

import "strings"

func chunkText(text string, limit int) []string {
	runes := []rune(text)
	if limit <= 0 || len(runes) <= limit {
		return []string{text}
	}

	var chunks []string
	remaining := runes
	for len(remaining) > limit {
		cut := lastRuneIndexAny(remaining[:limit], "\n ")
		if cut < limit/2 {
			cut = limit
		}
		chunk := strings.TrimRight(string(remaining[:cut]), " \n")
		if chunk == "" {
			chunk = string(remaining[:limit])
			cut = limit
		}
		chunks = append(chunks, chunk)
		remaining = []rune(strings.TrimLeft(string(remaining[cut:]), " \n"))
	}
	if len(remaining) > 0 {
		chunks = append(chunks, string(remaining))
	}
	return chunks
}

func lastRuneIndexAny(values []rune, chars string) int {
	for i := len(values) - 1; i >= 0; i-- {
		if strings.ContainsRune(chars, values[i]) {
			return i
		}
	}
	return -1
}
