package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestProfilePropertiesAndCanUploadSkin 断言按档案属性里的 uploadableTextures 判断能否上传皮肤。
func TestProfilePropertiesAndCanUploadSkin(t *testing.T) {
	var gotPath string
	mux := http.NewServeMux()
	mux.HandleFunc("/sessionserver/session/minecraft/profile/", func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":   "b50ad385829d3141a2167e7d7539ba7f",
			"name": "Alex",
			"properties": []map[string]any{
				{"name": "textures", "value": "e30="},
				{"name": "uploadableTextures", "value": "skin,cape"},
			},
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	properties, err := client.ProfileProperties(context.Background(), server.URL+"/", "B50AD385-829D-3141-A216-7E7D7539BA7F")
	if err != nil {
		t.Fatalf("查询档案属性失败: %v", err)
	}
	if gotPath != "/sessionserver/session/minecraft/profile/b50ad385829d3141a2167e7d7539ba7f" {
		t.Errorf("请求路径 = %q，期望用紧凑小写 UUID", gotPath)
	}
	if properties["uploadableTextures"] != "skin,cape" {
		t.Errorf("uploadableTextures = %q", properties["uploadableTextures"])
	}
	if properties["textures"] != "e30=" {
		t.Errorf("textures = %q", properties["textures"])
	}

	if !client.CanUploadSkin(context.Background(), server.URL+"/", "b50ad385-829d-3141-a216-7e7d7539ba7f") {
		t.Error("uploadableTextures 含 skin 时应当可以上传皮肤")
	}
}

// TestCanUploadSkinRejectsWhenNotAllowed 断言没有该属性（或属性不含 skin）时不能上传。
func TestCanUploadSkinRejectsWhenNotAllowed(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/sessionserver/session/minecraft/profile/abc", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "abc", "name": "Alex"})
	})
	mux.HandleFunc("/sessionserver/session/minecraft/profile/def", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "def", "name": "Alex",
			"properties": []map[string]any{{"name": "uploadableTextures", "value": "cape"}},
		})
	})
	mux.HandleFunc("/sessionserver/session/minecraft/profile/ghi", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	client := NewAuthlibClient(server.Client())

	if client.CanUploadSkin(context.Background(), server.URL+"/", "abc") {
		t.Error("没有 uploadableTextures 属性时不该允许上传")
	}
	if client.CanUploadSkin(context.Background(), server.URL+"/", "def") {
		t.Error("uploadableTextures 只有 cape 时不该允许上传")
	}
	if client.CanUploadSkin(context.Background(), server.URL+"/", "ghi") {
		t.Error("204 响应时不该允许上传")
	}
	// 地址非法/角色 UUID 非法：当作不能上传，不 panic。
	if client.CanUploadSkin(context.Background(), "https://", "abc") {
		t.Error("认证服务器地址非法时不该允许上传")
	}
}

// TestProfilePropertiesMissingCharacter 断言角色不存在时的错误文案。
func TestProfilePropertiesMissingCharacter(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/sessionserver/session/minecraft/profile/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	client := NewAuthlibClient(server.Client())
	_, err := client.ProfileProperties(context.Background(), server.URL+"/", "b50ad385829d3141a2167e7d7539ba7f")
	if err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Errorf("角色不存在时应当报错，实际: %v", err)
	}
}

// TestUploadableTexturesHas 断言属性值解析的大小写与空白容忍。
func TestUploadableTexturesHas(t *testing.T) {
	cases := map[string]bool{
		"skin":         true,
		"SKIN,CAPE":    true,
		" cape , skin": true,
		"cape":         false,
		"":             false,
		"skins":        false,
	}
	for value, want := range cases {
		if got := uploadableTexturesHas(value, "SKIN"); got != want {
			t.Errorf("uploadableTexturesHas(%q) = %v，期望 %v", value, got, want)
		}
	}
}
