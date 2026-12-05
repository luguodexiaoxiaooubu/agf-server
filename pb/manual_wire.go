// 通用手写 protobuf 读写辅助（t24 P0 协议批）。
//
// 为什么需要：t24 的 14 条 P0 协议里有 12 条 message 在 pb_to_proto 还原时
// 丢失（client_dump/protos 只保留了引用，没有 message 声明），protoc 生成物
// 里也没有。既有的 9 个 *_manual.go 各自重复 protowire 样板，14 条再抄一遍
// 会有约 1500 行重复代码且极易在 wire type 上出错。
//
// 本文件只提供「写字段 / 读字段」两个最小抽象，语义严格对齐 proto2 的
// required/optional/repeated：调用方决定写哪些字段，读方按字段号取值，
// 未知字段一律跳过（客户端版本漂移时不至于整包解析失败）。
package pb

import (
	"fmt"
	"math"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// WireBuf 是手写编码的增量缓冲区。
//
// 注意接收者是有意的指针：写操作就地追加到底层切片，调用点不必写
// 「b = b.Varint(...)」这种极易漏写的赋值（漏写会静默产出空包）。
type WireBuf struct {
	buf []byte
}

// NewWireBuf 预分配 capHint 字节。
func NewWireBuf(capHint int) *WireBuf {
	return &WireBuf{buf: make([]byte, 0, capHint)}
}

// Bytes 返回编码结果。
func (b *WireBuf) Bytes() []byte { return b.buf }

// Varint 写一个 varint 字段（int32/int64/bool/enum 共用）。
func (b *WireBuf) Varint(num int32, v int64) *WireBuf {
	b.buf = protowire.AppendTag(b.buf, protowire.Number(num), protowire.VarintType)
	b.buf = protowire.AppendVarint(b.buf, uint64(v))
	return b
}

// Bool 写一个 bool 字段（0/1）。
func (b *WireBuf) Bool(num int32, v bool) *WireBuf {
	if v {
		return b.Varint(num, 1)
	}
	return b.Varint(num, 0)
}

// String 写一个 string 字段。
func (b *WireBuf) String(num int32, s string) *WireBuf {
	b.buf = protowire.AppendTag(b.buf, protowire.Number(num), protowire.BytesType)
	b.buf = protowire.AppendString(b.buf, s)
	return b
}

// Msg 写一个嵌套 message 字段（payload 是已编码的子消息）。
func (b *WireBuf) Msg(num int32, payload []byte) *WireBuf {
	b.buf = protowire.AppendTag(b.buf, protowire.Number(num), protowire.BytesType)
	b.buf = protowire.AppendBytes(b.buf, payload)
	return b
}

// RawBytes 写一个 bytes 字段（同 Msg 语义）。
func (b *WireBuf) RawBytes(num int32, payload []byte) *WireBuf {
	return b.Msg(num, payload)
}

// Fixed32 写一个 fixed32 字段。
func (b *WireBuf) Fixed32(num int32, v uint32) *WireBuf {
	b.buf = protowire.AppendTag(b.buf, protowire.Number(num), protowire.Fixed32Type)
	b.buf = protowire.AppendFixed32(b.buf, v)
	return b
}

// Fixed64 写一个 fixed64 字段。
func (b *WireBuf) Fixed64(num int32, v uint64) *WireBuf {
	b.buf = protowire.AppendTag(b.buf, protowire.Number(num), protowire.Fixed64Type)
	b.buf = protowire.AppendFixed64(b.buf, v)
	return b
}

// SFixed32 写一个 sfixed32 字段。
func (b *WireBuf) SFixed32(num int32, v int32) *WireBuf {
	return b.Fixed32(num, uint32(v))
}

// SFixed64 写一个 sfixed64 字段。
func (b *WireBuf) SFixed64(num int32, v int64) *WireBuf {
	return b.Fixed64(num, uint64(v))
}

// Float32 写一个 float (fixed32) 字段。
func (b *WireBuf) Float32(num int32, v float32) *WireBuf {
	return b.Fixed32(num, math.Float32bits(v))
}

// Float64 写一个 double (fixed64) 字段。
func (b *WireBuf) Float64(num int32, v float64) *WireBuf {
	return b.Fixed64(num, math.Float64bits(v))
}

// Int64s 写一个 unpacked repeated int64 字段。
func (b *WireBuf) Int64s(num int32, vals []int64) *WireBuf {
	for _, v := range vals {
		b.Varint(num, v)
	}
	return b
}

// Uint32s 写一个 unpacked repeated uint32 字段。
func (b *WireBuf) Uint32s(num int32, vals []uint32) *WireBuf {
	for _, v := range vals {
		b.Varint(num, int64(v))
	}
	return b
}

// Uint64s 写一个 unpacked repeated uint64 字段。
func (b *WireBuf) Uint64s(num int32, vals []uint64) *WireBuf {
	for _, v := range vals {
		b.Varint(num, int64(v))
	}
	return b
}

// PackedInts 写一个 packed repeated int32 字段（length-delimited 打包段）。
//
// 【重要，t20/t34/t47 权威结论】本客户端全库 17 个 .proto / 1012 条消息 / 3140 个字段中，
// is_packed 声明总数恒为 0（全部 repeated 数值字段均为 proto2 默认 unpacked）。
// 向客户端下发 packed 段会导致 protoc-gen-lua 抛出 "Tag had invalid wire type" 异常，
// 必须一律使用 Ints（unpacked）下发。本方法仅供需要显式测试 packed 容错兼容的场景保留。
func (b *WireBuf) PackedInts(num int32, vals []int32) *WireBuf {
	if len(vals) == 0 {
		return b
	}
	payload := make([]byte, 0, len(vals)*2)
	for _, v := range vals {
		payload = protowire.AppendVarint(payload, uint64(int64(v)))
	}
	return b.Msg(num, payload)
}

// Ints 写一个 unpacked repeated int32 字段（每个元素独立 tag + varint）。
//
// 这是 proto2 的默认线格式，也是本工程客户端唯一能正确解码的形式
// （见 PackedInts 注释里的 t20 事故）。空切片不写任何字段（proto2 语义）。
func (b *WireBuf) Ints(num int32, vals []int32) *WireBuf {
	for _, v := range vals {
		b.Varint(num, int64(v))
	}
	return b
}

// Fields 是解码后的字段表：按字段号索引原始 wire 载荷。
type Fields struct {
	bytes   map[int32][][]byte
	vars    map[int32][]uint64
	fixed32 map[int32][]uint32
	fixed64 map[int32][]uint64
}

// ParseFields 解析任意 proto 载荷，未知/分组字段整体跳过。
func ParseFields(data []byte) (*Fields, error) {
	f := &Fields{
		bytes:   map[int32][][]byte{},
		vars:    map[int32][]uint64{},
		fixed32: map[int32][]uint32{},
		fixed64: map[int32][]uint64{},
	}
	for len(data) > 0 {
		num, typ, n := protowire.ConsumeTag(data)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		data = data[n:]
		switch typ {
		case protowire.VarintType:
			v, m := protowire.ConsumeVarint(data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			f.vars[int32(num)] = append(f.vars[int32(num)], v)
			data = data[m:]
		case protowire.BytesType:
			raw, m := protowire.ConsumeBytes(data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			cp := make([]byte, len(raw))
			copy(cp, raw)
			f.bytes[int32(num)] = append(f.bytes[int32(num)], cp)
			data = data[m:]
		case protowire.Fixed32Type:
			v, m := protowire.ConsumeFixed32(data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			f.fixed32[int32(num)] = append(f.fixed32[int32(num)], v)
			data = data[m:]
		case protowire.Fixed64Type:
			v, m := protowire.ConsumeFixed64(data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			f.fixed64[int32(num)] = append(f.fixed64[int32(num)], v)
			data = data[m:]
		default:
			m := protowire.ConsumeFieldValue(num, typ, data)
			if m < 0 {
				return nil, protowire.ParseError(m)
			}
			data = data[m:]
		}
	}
	return f, nil
}

// Has 报告字段是否出现。
func (f *Fields) Has(num int32) bool {
	if f == nil {
		return false
	}
	if _, ok := f.vars[num]; ok {
		return true
	}
	if _, ok := f.bytes[num]; ok {
		return true
	}
	if _, ok := f.fixed32[num]; ok {
		return true
	}
	_, ok := f.fixed64[num]
	return ok
}

// Int64 取 varint 字段值，缺省 0。遵循 proto2 规范：重复出现时取最后一个（last value wins）。
func (f *Fields) Int64(num int32) int64 {
	if f == nil {
		return 0
	}
	if vs := f.vars[num]; len(vs) > 0 {
		return int64(vs[len(vs)-1])
	}
	// 兼容非 packed 编码的 repeated int32 首尾元素。
	if bs := f.bytes[num]; len(bs) > 0 {
		lastBytes := bs[len(bs)-1]
		if v, n := protowire.ConsumeVarint(lastBytes); n > 0 {
			return int64(v)
		}
	}
	return 0
}

// Int32 取 int32 字段值。
func (f *Fields) Int32(num int32) int32 { return int32(f.Int64(num)) }

// Int32Or 取 int32 字段值，缺省返回 def。
func (f *Fields) Int32Or(num int32, def int32) int32 {
	if !f.Has(num) {
		return def
	}
	return f.Int32(num)
}

// Bool 取 bool 字段值。
func (f *Fields) Bool(num int32) bool { return f.Int64(num) != 0 }

// String 取 string 字段值。
func (f *Fields) String(num int32) string {
	if f == nil {
		return ""
	}
	if bs := f.bytes[num]; len(bs) > 0 {
		return string(bs[len(bs)-1])
	}
	return ""
}

// Bytes 取 bytes 字段值。
func (f *Fields) Bytes(num int32) []byte {
	if f == nil {
		return nil
	}
	if bs := f.bytes[num]; len(bs) > 0 {
		return bs[len(bs)-1]
	}
	return nil
}

// Fixed32 取 fixed32 字段值（last value wins）。
func (f *Fields) Fixed32(num int32) uint32 {
	if f == nil {
		return 0
	}
	if vs := f.fixed32[num]; len(vs) > 0 {
		return vs[len(vs)-1]
	}
	return 0
}

// SFixed32 取 sfixed32 字段值（last value wins）。
func (f *Fields) SFixed32(num int32) int32 {
	return int32(f.Fixed32(num))
}

// Float32 取 float (fixed32) 字段值（last value wins）。
func (f *Fields) Float32(num int32) float32 {
	return math.Float32frombits(f.Fixed32(num))
}

// Fixed64 取 fixed64 字段值（last value wins）。
func (f *Fields) Fixed64(num int32) uint64 {
	if f == nil {
		return 0
	}
	if vs := f.fixed64[num]; len(vs) > 0 {
		return vs[len(vs)-1]
	}
	return 0
}

// SFixed64 取 sfixed64 字段值（last value wins）。
func (f *Fields) SFixed64(num int32) int64 {
	return int64(f.Fixed64(num))
}

// Float64 取 double (fixed64) 字段值（last value wins）。
func (f *Fields) Float64(num int32) float64 {
	return math.Float64frombits(f.Fixed64(num))
}

// Msgs 取 repeated message/bytes 字段的全部载荷。
func (f *Fields) Msgs(num int32) [][]byte {
	if f == nil {
		return nil
	}
	return f.bytes[num]
}

// Int32s 取 repeated int32 字段（packed 与非 packed 都支持）。
func (f *Fields) Int32s(num int32) []int32 {
	if f == nil {
		return nil
	}
	var out []int32
	for _, raw := range f.bytes[num] {
		for len(raw) > 0 {
			v, n := protowire.ConsumeVarint(raw)
			if n < 0 {
				break
			}
			out = append(out, int32(v))
			raw = raw[n:]
		}
	}
	for _, v := range f.vars[num] {
		out = append(out, int32(v))
	}
	return out
}

// Int64s 取 repeated int64 字段。
func (f *Fields) Int64s(num int32) []int64 {
	if f == nil {
		return nil
	}
	var out []int64
	for _, raw := range f.bytes[num] {
		for len(raw) > 0 {
			v, n := protowire.ConsumeVarint(raw)
			if n < 0 {
				break
			}
			out = append(out, int64(v))
			raw = raw[n:]
		}
	}
	for _, v := range f.vars[num] {
		out = append(out, int64(v))
	}
	return out
}

// Uint32s 取 repeated uint32 字段。
func (f *Fields) Uint32s(num int32) []uint32 {
	if f == nil {
		return nil
	}
	var out []uint32
	for _, raw := range f.bytes[num] {
		for len(raw) > 0 {
			v, n := protowire.ConsumeVarint(raw)
			if n < 0 {
				break
			}
			out = append(out, uint32(v))
			raw = raw[n:]
		}
	}
	for _, v := range f.vars[num] {
		out = append(out, uint32(v))
	}
	return out
}

// Sub 解析嵌套子消息（以最后一个出现的值为准）。
func (f *Fields) Sub(num int32) (*Fields, error) {
	if f == nil || !f.Has(num) {
		return nil, nil
	}
	raw := f.Bytes(num)
	if len(raw) == 0 {
		return &Fields{
			bytes:   map[int32][][]byte{},
			vars:    map[int32][]uint64{},
			fixed32: map[int32][]uint32{},
			fixed64: map[int32][]uint64{},
		}, nil
	}
	return ParseFields(raw)
}

// Subs 解析 repeated 嵌套子消息列表。
func (f *Fields) Subs(num int32) ([]*Fields, error) {
	if f == nil {
		return nil, nil
	}
	rawList := f.Msgs(num)
	if len(rawList) == 0 {
		return nil, nil
	}
	out := make([]*Fields, 0, len(rawList))
	for _, raw := range rawList {
		sub, err := ParseFields(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, nil
}

// RequireField 在必填字段缺失时返回可读错误（调用方用于 req 校验）。
func (f *Fields) RequireField(num int32, name string) error {
	if !f.Has(num) {
		return fmt.Errorf("missing required field %d (%s)", num, name)
	}
	return nil
}

var protoUnmarshalPartial = proto.UnmarshalOptions{AllowPartial: true}
var protoMarshalPartial = proto.MarshalOptions{AllowPartial: true}

func rewardToREWARD(r *Reward) *REWARD {
	if r == nil {
		return nil
	}
	out := &REWARD{
		DefId:      proto.Int32(r.GetDefId()),
		Count:      proto.Int32(r.GetCount()),
		Extral:     r.Extral,
		Type:       r.Type,
		Sold:       r.Sold,
		Quality:    r.Quality,
		UpdateTime: r.UpdateTime,
	}
	if r.IsNew != nil {
		var v int32
		if *r.IsNew {
			v = 1
		}
		out.IsNew = &v
	}
	return out
}

func rewardsToREWARDs(list []*Reward) []*REWARD {
	if len(list) == 0 {
		return nil
	}
	out := make([]*REWARD, 0, len(list))
	for _, r := range list {
		if r != nil {
			out = append(out, rewardToREWARD(r))
		}
	}
	return out
}

func rewardFromREWARD(r *REWARD) *Reward {
	if r == nil {
		return nil
	}
	out := &Reward{
		DefId:      proto.Int32(r.GetDefId()),
		Count:      proto.Int32(r.GetCount()),
		Extral:     r.Extral,
		Type:       r.Type,
		Sold:       r.Sold,
		Quality:    r.Quality,
		UpdateTime: r.UpdateTime,
	}
	if r.IsNew != nil {
		v := *r.IsNew != 0
		out.IsNew = &v
	}
	return out
}

func rewardWireToREWARD(w *RewardWire) *REWARD {
	if w == nil {
		w = &RewardWire{}
	}
	out := &REWARD{
		DefId: proto.Int32(w.DefID),
		Count: proto.Int32(w.Count),
	}
	if w.IsNew {
		out.IsNew = proto.Int32(1)
	}
	if w.Extral != 0 {
		out.Extral = proto.Int32(w.Extral)
	}
	if w.Type != 0 {
		out.Type = proto.Int32(w.Type)
	}
	if w.Sold {
		out.Sold = proto.Bool(true)
	}
	if w.Quality != 0 {
		out.Quality = proto.Int32(w.Quality)
	}
	if w.UpdateTime != "" {
		out.UpdateTime = proto.String(w.UpdateTime)
	}
	return out
}

func rewardWireFromREWARD(r *REWARD) *RewardWire {
	if r == nil {
		return nil
	}
	return &RewardWire{
		DefID:      r.GetDefId(),
		Count:      r.GetCount(),
		IsNew:      r.GetIsNew() != 0,
		Extral:     r.GetExtral(),
		Type:       r.GetType(),
		Sold:       r.GetSold(),
		Quality:    r.GetQuality(),
		UpdateTime: r.GetUpdateTime(),
	}
}
