package config

import (
	"bytes"
	"encoding/json"
)

// IntList 是配表里「可能是 [1,2]，也可能是 {}」的整数数组字段。
//
// 实测 MapeventData_Xls：eventParam1 有 6098 行是数组、502 行是空对象 {}；
// eventParam2 更是「数组 / 空对象 / 数组的数组 / 缺省」四种形态并存。
// 若用 []int32 强类型，整个 MapeventData 的反序列化会失败 -> 配置加载
// fail-fast -> 服务端直接起不来。故此处做宽松解析：对象、null、缺省一律
// 视为空列表；数组里非整数的元素（如 eventParam2 里的 {id:...} 对象）跳过。
type IntList []int32

func (l *IntList) UnmarshalJSON(b []byte) error {
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) == 0 || bytes.Equal(trimmed, jsonNullLiteral) || trimmed[0] == '{' {
		*l = nil
		return nil
	}
	if arr, ok := parseFastInt32Array(trimmed); ok {
		*l = IntList(arr)
		return nil
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(trimmed, &arr); err == nil {
		out := make(IntList, 0, len(arr))
		for _, e := range arr {
			if v, ok := rawToInt(e); ok {
				out = append(out, v)
			}
		}
		*l = out
		return nil
	}
	// 少数列会退化成标量
	if v, ok := rawToInt(trimmed); ok {
		*l = IntList{v}
		return nil
	}
	*l = nil
	return nil
}

// IntListList 是配表里「可能是 [[1,2],[3,4]]，也可能是 `{}`」的二维整数数组字段。
//
// 实测 SectionData_Xls 的 drama / dramaEnd：主表与 _1 分片里，绝大多数行是
// `[[剧情类型, 剧情id], ...]`（如 `[[2, 90251002]]`），但 SectionData_Xls_1
// 的 260 行把该列导出成了空对象 `{}`（见 id=16500581 "2-MHS1"）。
// 若用 [][]int32 强类型，整个 SectionData 的反序列化会失败 -> 配置加载
// fail-fast -> 服务端起不来 / 所有关卡查询失效。故此处做宽松解析：
// 非数组、null、缺省一律视为 nil；数组里非数组的元素（对象/标量）跳过。
type IntListList [][]int32

func (l *IntListList) UnmarshalJSON(b []byte) error {
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) == 0 || bytes.Equal(trimmed, jsonNullLiteral) || trimmed[0] != '[' {
		*l = nil
		return nil
	}
	if len(trimmed) == 2 && trimmed[1] == ']' {
		*l = IntListList{}
		return nil
	}
	var outer []json.RawMessage
	if err := json.Unmarshal(trimmed, &outer); err != nil {
		*l = nil
		return nil
	}
	out := make(IntListList, 0, len(outer))
	for _, e := range outer {
		inner := bytes.TrimSpace(e)
		if len(inner) == 0 || bytes.Equal(inner, jsonNullLiteral) {
			continue
		}
		if inner[0] != '[' {
			// 元素退化成标量/对象时，跳过这一项而不是整表失败。
			continue
		}
		if row, ok := parseFastInt32Array(inner); ok {
			out = append(out, row)
			continue
		}
		var arr []json.RawMessage
		if err := json.Unmarshal(inner, &arr); err != nil {
			continue
		}
		row := make([]int32, 0, len(arr))
		for _, x := range arr {
			if v, ok := rawToInt(x); ok {
				row = append(row, v)
			}
		}
		out = append(out, row)
	}
	*l = out
	return nil
}
