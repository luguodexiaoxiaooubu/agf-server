// 手工编解码，来源 Cmd 6032（SetAutoConfBoss）。
//
// 为什么手写：protoc 生成物 pb/ChatAndBattle.pb.go 只有 AutoConfig
// （6001 下发用的 AutoConfig{autoSkill=1,bossFilter=2,bossOnly=3}），
// 并没有 6032 这一对消息；CmdDefine 只给了枚举值。
//
// 字段号铁律（client_dump/protos 逐条核对，勿顺排臆测）：
//
//	SetAutoConfBossC2S  { optional AUTOCONF autoConf = 1 }   PlayerAndMall.proto:603-605
//	SetAutoConfBoss_S2C { required int32 errorCode = 1 }     PlayerAndMall.proto:607-609
//	AutoConf            { optional int32 bossFilter = 1;
//	                      optional int32 bossOnly   = 2 }    Msg.proto:695-698
//
// 注意两处 AutoConf 字段号不同：
//
//	6032 传输用 AutoConf   ：bossFilter=1, bossOnly=2
//	6001 下发用 AutoConfig ：bossFilter=2, bossOnly=3（autoSkill=1 占位）
//
// 语义（t5 档案）：bossFilter 0=不介入 1=优先头目 2=优先傀儡群；
// bossOnly 是“必杀只对 BOSS”的技能门控，本任务只解析不落库
// （t5 已明确不实现 bossOnly 行为，避免增加未证实行为）。
package pb

import "fmt"

// AutoConfEntry == AUTOCONF (Msg.proto:695-698)。
type AutoConfEntry struct {
	BossFilter int32 // field 1：0=不介入 1=优先头目 2=优先傀儡群
	BossOnly   int32 // field 2：必杀限制（本任务只解析，不落库）
}

// SetAutoConfBossReq == SetAutoConfBossC2S (6032 Req)。
type SetAutoConfBossReq struct {
	HasAutoConf bool          // field 1 是否携带（optional）
	AutoConf    AutoConfEntry // field 1 解出的内容
}

// UnmarshalSetAutoConfBossReq 解析 6032 Req（含嵌套 AUTOCONF）。
func UnmarshalSetAutoConfBossReq(data []byte) (*SetAutoConfBossReq, error) {
	out := &SetAutoConfBossReq{}
	if len(data) == 0 {
		return out, nil
	}
	f, err := ParseFields(data)
	if err != nil {
		return nil, fmt.Errorf("SetAutoConfBoss: %w", err)
	}
	for _, payload := range f.Msgs(1) {
		cf, err := ParseFields(payload)
		if err != nil {
			return nil, fmt.Errorf("SetAutoConfBoss autoConf: %w", err)
		}
		out.HasAutoConf = true
		out.AutoConf = AutoConfEntry{
			BossFilter: cf.Int32(1),
			BossOnly:   cf.Int32(2),
		}
	}
	return out, nil
}

// MarshalSetAutoConfBossRsp 编码 6032 Rsp（SetAutoConfBoss_S2C 只有 errorCode）。
func MarshalSetAutoConfBossRsp(errorCode int32) ([]byte, error) {
	b := NewWireBuf(16)
	b.Varint(1, int64(errorCode))
	return b.Bytes(), nil
}
