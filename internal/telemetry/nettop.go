package telemetry

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
)

// parseNettopCSV 从 macOS nettop -P -L 1 -x 的 CSV 输出中解析进程累计收发字节数。
// 按列名识别 bytes_in/bytes_out，兼容不同 macOS 版本的列顺序；同一输出中的多行会求和。
func parseNettopCSV(output []byte) (uint64, bool) {
	reader := csv.NewReader(bytes.NewReader(output))
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	inIndex, outIndex := -1, -1
	var total uint64
	headerSeen := false
	for {
		record, err := reader.Read()
		if err != nil {
			break
		}
		if nextIn, nextOut, ok := nettopHeaderIndexes(record); ok {
			inIndex, outIndex = nextIn, nextOut
			headerSeen = true
			continue
		}
		if inIndex < 0 || outIndex < 0 || len(record) <= max(inIndex, outIndex) {
			continue
		}
		received, errIn := parseNettopNumber(record[inIndex])
		sent, errOut := parseNettopNumber(record[outIndex])
		if errIn != nil || errOut != nil {
			continue
		}
		total += received + sent
	}
	return total, headerSeen
}

func parseNettopNumber(value string) (uint64, error) {
	return strconv.ParseUint(strings.ReplaceAll(strings.TrimSpace(value), ",", ""), 10, 64)
}

func nettopHeaderIndexes(record []string) (int, int, bool) {
	inIndex, outIndex := -1, -1
	for index, cell := range record {
		name := strings.ToLower(strings.TrimSpace(cell))
		switch {
		case inIndex < 0 && (name == "bytes_in" || name == "bytesin" ||
			name == "rx_bytes" || name == "rxbytes" ||
			strings.Contains(name, "bytes_in")):
			inIndex = index
		case outIndex < 0 && (name == "bytes_out" || name == "bytesout" ||
			name == "tx_bytes" || name == "txbytes" ||
			strings.Contains(name, "bytes_out")):
			outIndex = index
		}
	}
	return inIndex, outIndex, inIndex >= 0 && outIndex >= 0
}
