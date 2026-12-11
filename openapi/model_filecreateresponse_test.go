package openapi

import (
	"encoding/json"
	"testing"
)

// TestFilecreateresponseLargeSize 覆盖 create 响应中的大文件 size：
// 6.3GB 超出 int32，必须按 int64 解析，否则上传成功后客户端会误判失败。
func TestFilecreateresponseLargeSize(t *testing.T) {
	var res Filecreateresponse
	if err := json.Unmarshal([]byte(`{"errno":0,"size":6326934196}`), &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got := res.GetSize(); got != 6326934196 {
		t.Fatalf("size = %d, want 6326934196", got)
	}
}
