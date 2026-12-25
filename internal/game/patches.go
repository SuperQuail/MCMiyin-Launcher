package game

import (
	"bytes"
	"encoding/json"
	"math"
	"sort"
	"strings"
)

// 这一组实现 HMCL 3.17 版本清单（GameInstanceManifest）里 patches 数组的重建：
// HMCL 3.17 新建的加载器实例不写合并后的顶层 libraries / mainClass / arguments，
// 而是把「基础游戏 + 各个加载器」写成 patches 数组，由 GameInstanceManifest 的
// reconstructByPatches / Builder.merge 合并出等价的完整版本描述。
//
// 这里把合并结果重新写成标准版本描述（顶层字段），使扫描、启动与补全共用一套
// 已经能处理标准版本 JSON 的逻辑。

// patchComponentGame 是基础游戏组件在 patches 里的 id。
const patchComponentGame = "game"

// patchOverrideFields 是 patch 里「写了就覆盖已有值」的字段（对齐 HMCL
// GameInstanceManifest.Builder.merge：标量与对象字段都由 patch 覆盖）。
var patchOverrideFields = []string{
	"minecraftArguments",
	"mainClass",
	"assets",
	"complianceLevel",
	"assetIndex",
	"javaVersion",
	"downloads",
	"logging",
	"type",
	"time",
	"releaseTime",
}

// ResolveVersionPatches 把版本描述文件里 patches 数组重建为等价的标准版本描述。
//
// 返回重建后的 JSON 与基础游戏版本号：
//   - 原文件没有 patches（或 patches 为空）时原样返回，第二个返回值为空串；
//   - 基础游戏版本号取自 patches 里 id 为 "game" 的组件的 version 字段（HMCL 3.17 的
//     根清单不写 inheritsFrom，游戏版本只记在这个 patch 里），没有该组件时为空串。
//
// 合并规则对齐 HMCL：
//   - root 为 true 的清单只保留 id 与 patches，其余顶层字段被丢弃；
//   - patch 按 priority 升序（缺省按最小整数，稳定排序）依次合并；
//   - libraries 的库声明插在已有库之前（priority 高的 patch 库排在前面）；
//   - arguments 已有在前、patch 在后；compatibilityRules 同理；
//   - minimumLauncherVersion 取较大值；
//   - 没有 inheritsFrom 的清单把 jar 默认成 id（客户端 jar 用实例自己的）。
func ResolveVersionPatches(data []byte) ([]byte, string, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, "", err
	}
	rawPatches, ok := doc["patches"]
	if !ok || isJSONNull(rawPatches) {
		return data, "", nil
	}
	var rawList []json.RawMessage
	if err := json.Unmarshal(rawPatches, &rawList); err != nil || len(rawList) == 0 {
		return data, "", nil
	}

	type patchEntry struct {
		priority int
		fields   map[string]json.RawMessage
	}
	patches := make([]patchEntry, 0, len(rawList))
	gameVersion := ""
	for _, raw := range rawList {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil || len(fields) == 0 {
			continue
		}
		entry := patchEntry{priority: math.MinInt32, fields: fields}
		if rawPriority, ok := fields["priority"]; ok && !isJSONNull(rawPriority) {
			var n int
			if err := json.Unmarshal(rawPriority, &n); err == nil {
				entry.priority = n
			}
		}
		if gameVersion == "" && jsonStringOf(fields["id"]) == patchComponentGame {
			gameVersion = jsonStringOf(fields["version"])
		}
		patches = append(patches, entry)
	}
	if len(patches) == 0 {
		return data, "", nil
	}
	// 稳定排序：priority 相同的 patch 保持原有顺序（对齐 HMCL 的 stream.sorted）。
	sort.SliceStable(patches, func(i, j int) bool { return patches[i].priority < patches[j].priority })

	// 根清单（root=true）只保留 id 与 patches；其余清单保留全部顶层字段。
	base := make(map[string]json.RawMessage, len(doc)+4)
	if !jsonBoolOf(doc["root"]) {
		for key, value := range doc {
			if key == "patches" {
				continue
			}
			base[key] = value
		}
	}
	if id, ok := doc["id"]; ok && !isJSONNull(id) {
		base["id"] = id
	}
	if jsonBoolOf(doc["root"]) {
		base["root"] = json.RawMessage("true")
	}
	// 没有 inheritsFrom 的清单把 jar 默认成 id：客户端 jar 用实例自己的那个。
	if jsonStringOf(doc["inheritsFrom"]) == "" {
		if jar, ok := doc["jar"]; ok && !isJSONNull(jar) {
			base["jar"] = jar
		} else if id, ok := base["id"]; ok {
			base["jar"] = id
		}
	}

	for _, entry := range patches {
		if err := mergePatchFields(base, entry.fields); err != nil {
			return nil, "", err
		}
	}
	delete(base, "patches")

	out, err := json.Marshal(base)
	if err != nil {
		return nil, "", err
	}
	return out, gameVersion, nil
}

// mergePatchFields 把一个 patch 合并进 base（对齐 HMCL GameInstanceManifest.Builder.merge）。
func mergePatchFields(base, patch map[string]json.RawMessage) error {
	for _, key := range patchOverrideFields {
		if value, ok := patch[key]; ok && !isJSONNull(value) {
			base[key] = value
		}
	}
	// libraries：patch 的库声明排在已有库之前（HMCL Lang.merge(patch.libraries, this.libraries)）。
	if value, ok := patch["libraries"]; ok && !isJSONNull(value) {
		merged, err := concatRawArrays(value, base["libraries"])
		if err != nil {
			return err
		}
		base["libraries"] = merged
	}
	// arguments：已有参数在前、patch 的参数在后。
	if value, ok := patch["arguments"]; ok && !isJSONNull(value) {
		merged, err := mergeRawArguments(base["arguments"], value)
		if err != nil {
			return err
		}
		base["arguments"] = merged
	}
	// compatibilityRules：已有在前、patch 在后。
	if value, ok := patch["compatibilityRules"]; ok && !isJSONNull(value) {
		merged, err := concatRawArrays(base["compatibilityRules"], value)
		if err != nil {
			return err
		}
		base["compatibilityRules"] = merged
	}
	// minimumLauncherVersion：取较大值。
	if value, ok := patch["minimumLauncherVersion"]; ok && !isJSONNull(value) {
		merged, err := maxRawInt(base["minimumLauncherVersion"], value)
		if err != nil {
			return err
		}
		base["minimumLauncherVersion"] = merged
	}
	return nil
}

// concatRawArrays 把两个 JSON 数组拼成一个（第一个在前）；任一为空时返回另一个。
func concatRawArrays(first, second json.RawMessage) (json.RawMessage, error) {
	a, err := decodeRawArray(first)
	if err != nil {
		return nil, err
	}
	b, err := decodeRawArray(second)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		if len(first) > 0 && !isJSONNull(first) {
			return first, nil
		}
	}
	if len(a) == 0 && len(b) == 0 {
		return json.RawMessage("[]"), nil
	}
	out := make([]json.RawMessage, 0, len(a)+len(b))
	out = append(out, a...)
	out = append(out, b...)
	return json.Marshal(out)
}

// decodeRawArray 把 JSON 数组解成元素列表；空值或 null 返回 nil。
func decodeRawArray(raw json.RawMessage) ([]json.RawMessage, error) {
	if len(bytes.TrimSpace(raw)) == 0 || isJSONNull(raw) {
		return nil, nil
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	return list, nil
}

// mergeRawArguments 合并两段 arguments（对齐 HMCL Arguments.merge）：
// 任一为空时取另一个；都有时 game 与 jvm 分别「前者在前、后者在后」拼接。
func mergeRawArguments(first, second json.RawMessage) (json.RawMessage, error) {
	if len(bytes.TrimSpace(first)) == 0 || isJSONNull(first) {
		return second, nil
	}
	if len(bytes.TrimSpace(second)) == 0 || isJSONNull(second) {
		return first, nil
	}
	type rawArguments struct {
		Game []json.RawMessage `json:"game,omitempty"`
		JVM  []json.RawMessage `json:"jvm,omitempty"`
	}
	var a, b rawArguments
	if err := json.Unmarshal(first, &a); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(second, &b); err != nil {
		return nil, err
	}
	merged := rawArguments{}
	if len(a.Game)+len(b.Game) > 0 {
		merged.Game = append(append(make([]json.RawMessage, 0, len(a.Game)+len(b.Game)), a.Game...), b.Game...)
	}
	if len(a.JVM)+len(b.JVM) > 0 {
		merged.JVM = append(append(make([]json.RawMessage, 0, len(a.JVM)+len(b.JVM)), a.JVM...), b.JVM...)
	}
	return json.Marshal(merged)
}

// maxRawInt 返回两个 JSON 整数里较大的那个；任一缺失时取另一个。
func maxRawInt(first, second json.RawMessage) (json.RawMessage, error) {
	if len(bytes.TrimSpace(first)) == 0 || isJSONNull(first) {
		return second, nil
	}
	if len(bytes.TrimSpace(second)) == 0 || isJSONNull(second) {
		return first, nil
	}
	var a, b int
	if err := json.Unmarshal(first, &a); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(second, &b); err != nil {
		return nil, err
	}
	if a >= b {
		return first, nil
	}
	return second, nil
}

// isJSONNull 判断原始 JSON 值是否是 null（或为空）。
func isJSONNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

// jsonStringOf 取原始 JSON 字符串的值；不是字符串时返回空串。
func jsonStringOf(raw json.RawMessage) string {
	if isJSONNull(raw) {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return strings.TrimSpace(s)
}

// jsonBoolOf 取原始 JSON 布尔值；缺失或不是布尔时返回 false。
func jsonBoolOf(raw json.RawMessage) bool {
	if isJSONNull(raw) {
		return false
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err != nil {
		return false
	}
	return b
}
