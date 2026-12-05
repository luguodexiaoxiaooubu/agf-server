package pb

// ============================================================================
// 任务族（8001 TaskList / 8002 GetTaskReward / 8003 TaskListPush）与
// 规划训练 10028 Experience_S2C_Push 的手写线格式。
//
// 【为什么必须手写 TASKINFO】
// 客户端 TASKINFO 定义在 client_dump/protos/Msg.proto:762-770：
//     taskId=1 req, curSchedule=2 req, maxSchedule=3 req, state=4 req,
//     time=5 req, type=6 req, openTime=7 opt
// 而 server/pb/PveAndTask.pb.go:1960 的生成物 pb.TaskInfo 是【旧版不兼容】：
//     TaskId=1, CurSchedule=2, MaxSchedule=3, State=4,
//     Reward=5 (repeated REWARD), TaskOrder=6 (required string)
// 直接 Marshal 生成物会把 5 号字段发成子消息、6 号发成 length-delimited
// 字符串 —— 客户端按 varint 解析 5/6 号会解出垃圾（type 变成 Reward 的长度、
// time 变成 TaskOrder 的首字节），任务页签与倒计时全错。
// 因此所有对外可见的任务条目都用本文件的手写 marshal。
//
// 【容器为什么可以继续用生成物】
// TaskList_S2C_Push{tasks=1,renown=2}、TaskList_S2C{errorCode=1,tasks=2,renown=3}、
// GetTaskReward_S2C{errorCode=1,task=2,rewards=3,renown=4} 的字段号与客户端
// （PveAndTask.proto:171-196）**完全一致**，只有内部 TASKINFO 不同。
// 所以本文件另提供整包 marshal，把 tasks 段按手写 TASKINFO 拼进去。
// ============================================================================

import (
	"fmt"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
)

// WireTaskInfo 是客户端 TASKINFO 的服务端投影（7 字段全可变长）。
type WireTaskInfo struct {
	TaskID      int32
	CurSchedule int32
	MaxSchedule int32
	State       int32
	Time        int32
	Type        int32
	OpenTime    int32
	// OpenTimeSet=false 时不写 field7（optional，缺省 0 与不写等价，
	// 但活动任务用 openTime 做「未来开放」判断，显式区分更安全）。
	OpenTimeSet bool
}

// MarshalTaskInfo 按客户端 TASKINFO 线格式编码（field1..6 必写，field7 可选）。
func MarshalTaskInfo(t *WireTaskInfo) []byte {
	if t == nil {
		return nil
	}
	var b []byte
	b = appendVarintField(b, 1, t.TaskID)
	b = appendVarintField(b, 2, t.CurSchedule)
	b = appendVarintField(b, 3, t.MaxSchedule)
	b = appendVarintField(b, 4, t.State)
	b = appendVarintField(b, 5, t.Time)
	b = appendVarintField(b, 6, t.Type)
	if t.OpenTimeSet || t.OpenTime != 0 {
		b = appendVarintField(b, 7, t.OpenTime)
	}
	return b
}

// UnmarshalTaskInfo 解析客户端 TASKINFO 线格式（供守护测试与回环校验）。
func UnmarshalTaskInfo(data []byte) (*WireTaskInfo, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, err
	}
	out := &WireTaskInfo{
		TaskID:      f.Int32(1),
		CurSchedule: f.Int32(2),
		MaxSchedule: f.Int32(3),
		State:       f.Int32(4),
		Time:        f.Int32(5),
		Type:        f.Int32(6),
		OpenTime:    f.Int32(7),
		OpenTimeSet: f.Has(7),
	}
	return out, nil
}

// MarshalTaskListPush 编码 8003 TaskList_S2C_Push{tasks=1,renown=2}。
//
// RENOWN 用生成物直接 Marshal（字段号与客户端一致，见 PveAndTask.pb.go:1892）。
func MarshalTaskListPush(tasks []*WireTaskInfo, renown []*Renown) ([]byte, error) {
	var b []byte
	for _, t := range tasks {
		b = appendMessageField(b, 1, MarshalTaskInfo(t))
	}
	for _, r := range renown {
		if r == nil {
			continue
		}
		raw, err := proto.Marshal(r)
		if err != nil {
			return nil, err
		}
		b = appendMessageField(b, 2, raw)
	}
	return b, nil
}

// MarshalGetTaskRewardS2C 编码 8002 GetTaskReward_S2C{errorCode=1,task=2,rewards=3,renown=4}。
func MarshalGetTaskRewardS2C(code int32, tasks []*WireTaskInfo, rewards []*Reward, renown []*Renown) ([]byte, error) {
	b := appendVarintField(nil, 1, code)
	for _, t := range tasks {
		b = appendMessageField(b, 2, MarshalTaskInfo(t))
	}
	for _, r := range rewards {
		if r == nil {
			continue
		}
		raw, err := proto.Marshal(r)
		if err != nil {
			return nil, err
		}
		b = appendMessageField(b, 3, raw)
	}
	for _, r := range renown {
		if r == nil {
			continue
		}
		raw, err := proto.Marshal(r)
		if err != nil {
			return nil, err
		}
		b = appendMessageField(b, 4, raw)
	}
	return b, nil
}

// ============================================================================
// 规划训练 10028 Experience_S2C_Push（PveAndTask.proto:267-314）
//
// EXPERIENCEINFO{taskId=1,curSchedule=2,maxSchedule=3,state=4,reward=5 rep REWARD,taskOrder=6 string}
// EXPERIENCE{id=1,stage=2,tasks=3 rep,isLock=4 bool}
// REWARDRESULT{reward=1 REWARD,get=2 bool,score=3}
// EXPERIENCE_S2C_PUSH{id=1,experience=2 rep,rewards=3 rep}
//
// 客户端 ExperienceDataManager.lua:46-72 InitData 逐条读这三个 repeated 列表，
// GetStageLock(stage) 对 experience[stage] 无 nil 守卫 ⇒ 每个 stage 都必须有条目。
// ============================================================================

// WireExperienceInfo 是 EXPERIENCEINFO 的服务端投影。
type WireExperienceInfo struct {
	TaskID      int32
	CurSchedule int32
	MaxSchedule int32
	State       int32
	Reward      []*Reward
	TaskOrder   string
}

// WireExperience 是 EXPERIENCE 的服务端投影。
type WireExperience struct {
	ID     int32
	Stage  int32
	Tasks  []*WireExperienceInfo
	IsLock bool
}

// WireRewardResult 是 REWARDRESULT 的服务端投影。
type WireRewardResult struct {
	Reward *Reward
	Get    bool
	Score  int32
}

func marshalExperienceInfo(i *WireExperienceInfo) ([]byte, error) {
	if i == nil {
		return nil, nil
	}
	var b []byte
	b = appendVarintField(b, 1, i.TaskID)
	b = appendVarintField(b, 2, i.CurSchedule)
	b = appendVarintField(b, 3, i.MaxSchedule)
	b = appendVarintField(b, 4, i.State)
	for _, r := range i.Reward {
		if r == nil {
			continue
		}
		raw, err := proto.Marshal(r)
		if err != nil {
			return nil, err
		}
		b = appendMessageField(b, 5, raw)
	}
	b = appendStringField(b, 6, i.TaskOrder)
	return b, nil
}

func marshalExperience(e *WireExperience) ([]byte, error) {
	if e == nil {
		return nil, nil
	}
	var b []byte
	b = appendVarintField(b, 1, e.ID)
	b = appendVarintField(b, 2, e.Stage)
	for _, t := range e.Tasks {
		raw, err := marshalExperienceInfo(t)
		if err != nil {
			return nil, err
		}
		b = appendMessageField(b, 3, raw)
	}
	b = appendBoolField(b, 4, e.IsLock)
	return b, nil
}

func marshalRewardResult(r *WireRewardResult) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	var b []byte
	if r.Reward != nil {
		raw, err := proto.Marshal(r.Reward)
		if err != nil {
			return nil, err
		}
		b = appendMessageField(b, 1, raw)
	} else {
		// reward 是 required：缺省时必须写一个空 REWARD（全 optional），
		// 否则客户端 ParseFromString 会报 required 缺失。
		b = appendMessageField(b, 1, nil)
	}
	b = appendBoolField(b, 2, r.Get)
	b = appendVarintField(b, 3, r.Score)
	return b, nil
}

// MarshalExperiencePush 编码 10028 Experience_S2C_Push{id=1,experience=2,rewards=3}。
func MarshalExperiencePush(id int32, experience []*WireExperience, rewards []*WireRewardResult) ([]byte, error) {
	b := appendVarintField(nil, 1, id)
	for _, e := range experience {
		raw, err := marshalExperience(e)
		if err != nil {
			return nil, err
		}
		b = appendMessageField(b, 2, raw)
	}
	for _, r := range rewards {
		raw, err := marshalRewardResult(r)
		if err != nil {
			return nil, err
		}
		b = appendMessageField(b, 3, raw)
	}
	return b, nil
}

// UnmarshalExperienceInfo 解析 EXPERIENCEINFO（守护测试与灰度回放用）。
//
// reward 是 repeated REWARD（生成物 pb.Reward 全 optional），逐条 proto.Unmarshal。
func UnmarshalExperienceInfo(data []byte) (*WireExperienceInfo, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, fmt.Errorf("EXPERIENCEINFO 解析失败: %w", err)
	}
	if err := f.RequireField(1, "EXPERIENCEINFO.taskId"); err != nil {
		return nil, err
	}
	info := &WireExperienceInfo{
		TaskID:      f.Int32Or(1, 0),
		CurSchedule: f.Int32Or(2, 0),
		MaxSchedule: f.Int32Or(3, 0),
		State:       f.Int32Or(4, 0),
		TaskOrder:   f.String(6),
	}
	for _, raw := range f.Msgs(5) {
		r := &Reward{}
		if err := proto.Unmarshal(raw, r); err != nil {
			return nil, fmt.Errorf("EXPERIENCEINFO.reward 解析失败: %w", err)
		}
		info.Reward = append(info.Reward, r)
	}
	return info, nil
}

// UnmarshalExperience 解析 EXPERIENCE{id=1,stage=2,tasks=3,isLock=4}。
func UnmarshalExperience(data []byte) (*WireExperience, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, fmt.Errorf("EXPERIENCE 解析失败: %w", err)
	}
	exp := &WireExperience{
		ID:     f.Int32Or(1, 0),
		Stage:  f.Int32Or(2, 0),
		IsLock: f.Bool(4),
	}
	for _, raw := range f.Msgs(3) {
		t, err := UnmarshalExperienceInfo(raw)
		if err != nil {
			return nil, err
		}
		exp.Tasks = append(exp.Tasks, t)
	}
	return exp, nil
}

// UnmarshalRewardResult 解析 REWARDRESULT{reward=1 required,get=2,score=3}。
func UnmarshalRewardResult(data []byte) (*WireRewardResult, error) {
	f, err := ParseFields(data)
	if err != nil {
		return nil, fmt.Errorf("REWARDRESULT 解析失败: %w", err)
	}
	if err := f.RequireField(1, "REWARDRESULT.reward"); err != nil {
		return nil, err
	}
	rr := &WireRewardResult{Get: f.Bool(2), Score: f.Int32Or(3, 0)}
	if raw := f.Bytes(1); len(raw) > 0 {
		r := &Reward{}
		if err := proto.Unmarshal(raw, r); err != nil {
			return nil, fmt.Errorf("REWARDRESULT.reward 解析失败: %w", err)
		}
		rr.Reward = r
	} else {
		// required 的空子消息（marshalRewardResult 的兜底分支）解出零值 REWARD。
		rr.Reward = &Reward{}
	}
	return rr, nil
}

// 确保 protowire 仍被引用（appendVarintField 在同包其它文件里用它构造 tag）。
var _ = protowire.Number(0)
