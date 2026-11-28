package services

import (
	"fmt"
	"sync/atomic"
	"testing"
)

// testDBSeq — bộ đếm tăng dần dùng để đặt tên DB in-memory.
//
// Trước đây tên DB dựa vào time.Now().UnixNano(); đồng hồ trên Windows có độ
// phân giải thô nên hai lần gọi liên tiếp có thể ra CÙNG một tên, khiến hai test
// dùng chung một DB in-memory (dữ liệu của test này rò sang test khác và làm
// test khác fail một cách khó hiểu). Bộ đếm loại bỏ hoàn toàn khả năng đó.
var testDBSeq atomic.Int64

func uniqueTestDBName(t *testing.T, prefix string) string {
	t.Helper()
	if prefix == "" {
		prefix = "test"
	}
	return fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", prefix, testDBSeq.Add(1))
}
