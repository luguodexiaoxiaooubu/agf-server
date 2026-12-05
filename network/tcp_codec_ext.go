package network

import (
	"bytes"
	"encoding/binary"

	"google.golang.org/protobuf/encoding/protowire"
)

// 本文件由 tcp_server.go 机械切分而来（零语义变更），承载裸 protobuf 编解码辅助（引导/同步包/varint）。

type promisePacket struct {
	command    int32
	sequenceID int64
	body       []byte
}

func parseChangeGuide(data []byte) []int32 {
	var list []int32
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			break
		}
		data = data[n:]
		f := tag >> 3
		w := tag & 7
		if f == 1 {
			if w == 0 { // varint
				val, vn := binary.Uvarint(data)
				if vn <= 0 {
					break
				}
				list = append(list, int32(val))
				data = data[vn:]
			} else if w == 2 { // packed
				l, ln := binary.Uvarint(data)
				if ln <= 0 || l > uint64(len(data)-ln) {
					break
				}
				packed := data[ln : ln+int(l)]
				data = data[ln+int(l):]
				for len(packed) > 0 {
					v, vn := binary.Uvarint(packed)
					if vn <= 0 {
						break
					}
					list = append(list, int32(v))
					packed = packed[vn:]
				}
			} else {
				break
			}
		} else {
			break
		}
	}
	return list
}

// appendVarintInt32 追加一个 int32 标量字段（含负值）。
// protowire.AppendVarint 只收 uint64，而 ErrorEnum 的 FAIL = -1 是常量：
// 直接 uint32(-1) 编译期溢出，必须经 int32 -> int64 -> uint64 做符号扩展，
// 这与 protobuf 对 int32 负数的 10 字节 varint 编码一致。
func appendVarintInt32(b []byte, num protowire.Number, v int32) []byte {
	b = protowire.AppendTag(b, num, protowire.VarintType)
	return protowire.AppendVarint(b, uint64(int64(v)))
}

func parseRecordGuideStep(data []byte) []int32 {
	var list []int32
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			break
		}
		data = data[n:]
		f := tag >> 3
		w := tag & 7
		if f == 1 && w == 2 { // repeated GUIDESTEP guide = 1
			l, ln := binary.Uvarint(data)
			if ln <= 0 || l > uint64(len(data)-ln) {
				break
			}
			gData := data[ln : ln+int(l)]
			data = data[ln+int(l):]
			for len(gData) > 0 {
				gtag, gn := binary.Uvarint(gData)
				if gn <= 0 {
					break
				}
				gData = gData[gn:]
				gf := gtag >> 3
				gw := gtag & 7
				if gf == 1 && gw == 0 { // guideId = 1
					gid, gvn := binary.Uvarint(gData)
					if gvn <= 0 {
						break
					}
					list = append(list, int32(gid))
					gData = gData[gvn:]
				} else {
					break
				}
			}
		} else {
			break
		}
	}
	return list
}

func parseSyncPacket(data []byte) []promisePacket {
	var packets []promisePacket
	for len(data) > 0 {
		tag, n := binary.Uvarint(data)
		if n <= 0 {
			break
		}
		data = data[n:]
		fieldNum := tag >> 3
		wireType := tag & 7
		if fieldNum == 1 && wireType == 2 { // repeated packet = 1
			length, ln := binary.Uvarint(data)
			if ln <= 0 || length > uint64(len(data)-ln) {
				break
			}
			ppData := data[ln : ln+int(length)]
			data = data[ln+int(length):]

			var pp promisePacket
		ppLoop:
			for len(ppData) > 0 {
				ptag, pn := binary.Uvarint(ppData)
				if pn <= 0 {
					break
				}
				ppData = ppData[pn:]
				pField := ptag >> 3
				pWire := ptag & 7
				switch {
				case pField == 1 && pWire == 0:
					val, vn := binary.Uvarint(ppData)
					if vn <= 0 {
						break ppLoop
					}
					pp.command = int32(val)
					ppData = ppData[vn:]
				case pField == 2 && pWire == 0:
					val, vn := binary.Uvarint(ppData)
					if vn <= 0 {
						break ppLoop
					}
					pp.sequenceID = int64(val)
					ppData = ppData[vn:]
				case pField == 3 && pWire == 2:
					blen, bn := binary.Uvarint(ppData)
					if bn <= 0 || blen > uint64(len(ppData)-bn) {
						break ppLoop
					}
					pp.body = ppData[bn : bn+int(blen)]
					ppData = ppData[bn+int(blen):]
				default:
					if skipLen := protowire.ConsumeFieldValue(protowire.Number(pField), protowire.Type(pWire), ppData); skipLen > 0 {
						ppData = ppData[skipLen:]
					} else {
						break ppLoop
					}
				}
			}
			packets = append(packets, pp)
		} else {
			break
		}
	}
	return packets
}

func encodeVarint(val uint64) []byte {
	var buf [10]byte
	n := binary.PutUvarint(buf[:], val)
	return buf[:n]
}

func buildSyncPacketS2C(packets []promisePacket) []byte {
	var buf bytes.Buffer
	// field 1: errorCode = 9 (Success)
	buf.WriteByte(0x08)
	buf.WriteByte(0x09)

	for _, pp := range packets {
		// 默认：内层 S2C 的 field 1 就是 errorCode（RecordGuideStep / ChangeGuide 均如此）。
		innerBody := []byte{0x08, 0x09} // inner errorCode = 9

		// 例外：PlayerPlotSkip_S2C{1:id int64, 2:errorCode int32} 的 field 1 是 id。
		// 若沿用 {0x08,0x09}，9 会写进 id、errorCode 留成零值 0；
		// 客户端 OnPlotSkipCallback 见 errorCode != 9 便走 ErrorMessageHandler(0)
		// → NeterrormsgData_Xls["0"] = "操作过于频繁"（跳过其实已生效，纯属假报错）。
		if pp.command == 10035 {
			reqID, _, _ := parsePlotSkip(pp.body)
			innerBody = encodePlotSkipS2C(reqID, 9) // 9 = Err_Success
		}

		var ppBuf bytes.Buffer
		ppBuf.WriteByte(0x08)
		ppBuf.Write(encodeVarint(uint64(pp.command)))
		ppBuf.WriteByte(0x10)
		ppBuf.Write(encodeVarint(uint64(pp.sequenceID)))
		ppBuf.WriteByte(0x1a)
		ppBuf.Write(encodeVarint(uint64(len(innerBody))))
		ppBuf.Write(innerBody)

		var srBuf bytes.Buffer
		srBuf.WriteByte(0x08)
		srBuf.WriteByte(0x09) // errorCode = 9
		srBuf.WriteByte(0x12)
		srBuf.Write(encodeVarint(uint64(ppBuf.Len())))
		srBuf.Write(ppBuf.Bytes())

		buf.WriteByte(0x12)
		buf.Write(encodeVarint(uint64(srBuf.Len())))
		buf.Write(srBuf.Bytes())
	}
	return buf.Bytes()
}
