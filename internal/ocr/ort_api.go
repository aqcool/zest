package ocr

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"unsafe"

	"github.com/ebitengine/purego"
)

type ortPointer = unsafe.Pointer

// ortAPIVersion 使用兼容 ONNX Runtime 1.20~1.32+ 的 C API 版本号。
const (
	ortAPIVersion    = 20
	ortLogWarning    = 2
	ortOptimizeAll   = 99
	ortArena         = 1
	ortMemoryDefault = 0
	onnxFloat32      = 1
	onnxInt32        = 6
	onnxInt64        = 7
)

// InputTensor 表示输入给 ONNX Runtime 的连续 float32 张量。
type InputTensor struct {
	Name   string
	Shape  []int64
	Values []float32
}

// OutputTensor 表示 ONNX Runtime 推理输出的张量副本。
type OutputTensor struct {
	Name    string
	Shape   []int64
	Float32 []float32
	Int32   []int32
	Int64   []int64
}

type ortCommonAPI struct {
	GetErrorMessage                 func(ortPointer) *byte                                                                             `slot:"2"`
	CreateEnv                       func(int32, *byte, *ortPointer) ortPointer                                                         `slot:"3"`
	Run                             func(ortPointer, ortPointer, **byte, *ortPointer, uintptr, **byte, uintptr, *ortPointer) ortPointer `slot:"9"`
	CreateSessionOptions            func(*ortPointer) ortPointer                                                                       `slot:"10"`
	SetSessionGraphOptimizationLevel func(ortPointer, int32) ortPointer                                                                `slot:"23"`
	SetIntraOpNumThreads            func(ortPointer, int32) ortPointer                                                                 `slot:"24"`
	SessionGetInputCount            func(ortPointer, *uintptr) ortPointer                                                              `slot:"30"`
	SessionGetOutputCount           func(ortPointer, *uintptr) ortPointer                                                              `slot:"31"`
	SessionGetInputName             func(ortPointer, uintptr, ortPointer, **byte) ortPointer                                           `slot:"36"`
	SessionGetOutputName            func(ortPointer, uintptr, ortPointer, **byte) ortPointer                                           `slot:"37"`
	CreateTensorWithDataAsOrtValue  func(ortPointer, ortPointer, uintptr, *int64, uintptr, int32, *ortPointer) ortPointer              `slot:"49"`
	GetTensorMutableData            func(ortPointer, *ortPointer) ortPointer                                                           `slot:"51"`
	GetTensorElementType            func(ortPointer, *int32) ortPointer                                                                `slot:"60"`
	GetDimensionsCount              func(ortPointer, *uintptr) ortPointer                                                              `slot:"61"`
	GetDimensions                   func(ortPointer, *int64, uintptr) ortPointer                                                       `slot:"62"`
	GetTensorShapeElementCount      func(ortPointer, *uintptr) ortPointer                                                              `slot:"64"`
	GetTensorTypeAndShape           func(ortPointer, *ortPointer) ortPointer                                                           `slot:"65"`
	CreateCpuMemoryInfo             func(int32, int32, *ortPointer) ortPointer                                                         `slot:"69"`
	AllocatorFree                   func(ortPointer, *byte) ortPointer                                                                 `slot:"76"`
	GetAllocatorWithDefaultOptions  func(*ortPointer) ortPointer                                                                       `slot:"78"`
	ReleaseEnv                      func(ortPointer)                                                                                   `slot:"92"`
	ReleaseStatus                   func(ortPointer)                                                                                   `slot:"93"`
	ReleaseMemoryInfo               func(ortPointer)                                                                                   `slot:"94"`
	ReleaseSession                  func(ortPointer)                                                                                   `slot:"95"`
	ReleaseValue                    func(ortPointer)                                                                                   `slot:"96"`
	ReleaseTensorTypeAndShapeInfo   func(ortPointer)                                                                                   `slot:"99"`
	ReleaseSessionOptions           func(ortPointer)                                                                                   `slot:"100"`
}

type ortRuntime struct {
	libHandle  uintptr
	api        ortCommonAPI
	table      ortPointer
	env        ortPointer
	cpu        ortPointer
	allocator  ortPointer
	createSess func(env ortPointer, modelPath string, opt ortPointer, out *ortPointer) ortPointer
}

type ortSession struct {
	handle  ortPointer
	inputs  [][]byte
	outputs [][]byte
}

func openORT(libPath string) (*ortRuntime, error) {
	libHandle, getBaseAddr, err := openNativeORT(libPath)
	if err != nil {
		return nil, err
	}

	rt := &ortRuntime{libHandle: libHandle}
	cleanup := func(e error) (*ortRuntime, error) {
		_ = rt.close()
		return nil, e
	}

	var getBase func() *uintptr
	purego.RegisterFunc(&getBase, getBaseAddr)
	base := getBase()
	if base == nil || *base == 0 {
		return cleanup(errors.New("ocr: OrtGetApiBase returned nil"))
	}

	var getAPI func(uint32) ortPointer
	purego.RegisterFunc(&getAPI, *base)
	table := getAPI(ortAPIVersion)
	if table == nil {
		return cleanup(fmt.Errorf("ocr: ONNX Runtime does not support C API version %d", ortAPIVersion))
	}
	rt.table = table

	target := reflect.ValueOf(&rt.api).Elem()
	ptrSize := unsafe.Sizeof(uintptr(0))
	for i := range target.NumField() {
		slotStr := target.Type().Field(i).Tag.Get("slot")
		idx, err := strconv.Atoi(slotStr)
		if err != nil {
			return cleanup(err)
		}
		addr := *(*uintptr)(unsafe.Add(table, uintptr(idx)*ptrSize))
		if addr == 0 {
			return cleanup(fmt.Errorf("ocr: ONNX Runtime missing slot %d (%s)", idx, target.Type().Field(i).Name))
		}
		purego.RegisterFunc(target.Field(i).Addr().Interface(), addr)
	}

	createAddr := *(*uintptr)(unsafe.Add(table, uintptr(7)*ptrSize))
	if createAddr == 0 {
		return cleanup(errors.New("ocr: ONNX Runtime missing CreateSession slot 7"))
	}
	rt.createSess = bindCreateSession(createAddr)

	logID := append([]byte("zest-ocr"), 0)
	if err := rt.status(rt.api.CreateEnv(ortLogWarning, &logID[0], &rt.env)); err != nil {
		return cleanup(err)
	}
	if err := rt.status(rt.api.CreateCpuMemoryInfo(ortArena, ortMemoryDefault, &rt.cpu)); err != nil {
		return cleanup(err)
	}
	if err := rt.status(rt.api.GetAllocatorWithDefaultOptions(&rt.allocator)); err != nil {
		return cleanup(err)
	}
	return rt, nil
}

func cString(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	if n == 0 {
		return ""
	}
	return string(unsafe.Slice(p, n))
}

func (n *ortRuntime) status(st ortPointer) error {
	if st == nil {
		return nil
	}
	msg := cString(n.api.GetErrorMessage(st))
	n.api.ReleaseStatus(st)
	if msg == "" {
		msg = "ONNX Runtime unknown error"
	}
	return errors.New(msg)
}

func (n *ortRuntime) openSession(modelPath string, threads int) (*ortSession, error) {
	var opt ortPointer
	if err := n.status(n.api.CreateSessionOptions(&opt)); err != nil {
		return nil, err
	}
	defer n.api.ReleaseSessionOptions(opt)

	if err := n.status(n.api.SetSessionGraphOptimizationLevel(opt, ortOptimizeAll)); err != nil {
		return nil, err
	}
	if threads > 0 {
		if err := n.status(n.api.SetIntraOpNumThreads(opt, int32(threads))); err != nil {
			return nil, err
		}
	}

	s := &ortSession{}
	if err := n.status(n.createSess(n.env, modelPath, opt, &s.handle)); err != nil {
		return nil, err
	}
	var err error
	s.inputs, err = n.names(s.handle, n.api.SessionGetInputCount, n.api.SessionGetInputName)
	if err == nil {
		s.outputs, err = n.names(s.handle, n.api.SessionGetOutputCount, n.api.SessionGetOutputName)
	}
	if err != nil {
		n.api.ReleaseSession(s.handle)
		return nil, err
	}
	return s, nil
}

func (n *ortRuntime) closeSession(s *ortSession) {
	if s != nil && s.handle != nil {
		n.api.ReleaseSession(s.handle)
		s.handle = nil
	}
}

func (n *ortRuntime) names(
	session ortPointer,
	countFn func(ortPointer, *uintptr) ortPointer,
	nameFn func(ortPointer, uintptr, ortPointer, **byte) ortPointer,
) ([][]byte, error) {
	var length uintptr
	if err := n.status(countFn(session, &length)); err != nil {
		return nil, err
	}
	if length == 0 || length > 256 {
		return nil, errors.New("ocr: invalid ONNX model io count")
	}
	names := make([][]byte, length)
	for i := range names {
		var value *byte
		if err := n.status(nameFn(session, uintptr(i), n.allocator, &value)); err != nil {
			return nil, err
		}
		names[i] = append([]byte(cString(value)), 0)
		if err := n.status(n.api.AllocatorFree(n.allocator, value)); err != nil {
			return nil, err
		}
	}
	return names, nil
}

func (n *ortRuntime) run(s *ortSession, inputs []InputTensor) ([]OutputTensor, error) {
	if s == nil || s.handle == nil {
		return nil, errors.New("ocr: nil ORT session")
	}
	if len(inputs) != len(s.inputs) {
		return nil, fmt.Errorf("ocr: expected %d inputs, got %d", len(s.inputs), len(inputs))
	}

	inputNames := make([]*byte, len(inputs))
	tensors := make([]ortPointer, len(inputs))
	var pin runtime.Pinner
	defer pin.Unpin()
	defer n.releaseValues(tensors)

	for i, name := range s.inputs {
		inputNames[i] = &name[0]
		label := string(name[:len(name)-1])
		index := slices.IndexFunc(inputs, func(in InputTensor) bool { return in.Name == label })
		if len(inputs) == 1 && inputs[0].Name == "" {
			index = 0
		}
		if index < 0 {
			return nil, fmt.Errorf("ocr: missing input tensor %q", label)
		}
		in := inputs[index]
		if !validTensor(in) {
			return nil, fmt.Errorf("ocr: invalid shape/data for input %q", label)
		}
		pin.Pin(&in.Values[0])
		pin.Pin(&in.Shape[0])
		if err := n.status(n.api.CreateTensorWithDataAsOrtValue(
			n.cpu,
			unsafe.Pointer(&in.Values[0]),
			uintptr(len(in.Values))*4,
			unsafe.SliceData(in.Shape),
			uintptr(len(in.Shape)),
			onnxFloat32,
			&tensors[i],
		)); err != nil {
			return nil, err
		}
	}

	outputNames := make([]*byte, len(s.outputs))
	for i, name := range s.outputs {
		outputNames[i] = &name[0]
	}
	values := make([]ortPointer, len(outputNames))
	defer n.releaseValues(values)

	if err := n.status(n.api.Run(
		s.handle,
		nil,
		&inputNames[0],
		&tensors[0],
		uintptr(len(tensors)),
		&outputNames[0],
		uintptr(len(outputNames)),
		&values[0],
	)); err != nil {
		return nil, err
	}

	outputs := make([]OutputTensor, len(values))
	for i, v := range values {
		t, err := n.output(string(s.outputs[i][:len(s.outputs[i])-1]), v)
		if err != nil {
			return nil, err
		}
		outputs[i] = t
	}
	return outputs, nil
}

func validTensor(in InputTensor) bool {
	rem := int64(len(in.Values))
	if rem == 0 || len(in.Shape) == 0 {
		return false
	}
	for _, s := range in.Shape {
		if s <= 0 || rem%s != 0 {
			return false
		}
		rem /= s
	}
	return rem == 1
}

func (n *ortRuntime) releaseValues(values []ortPointer) {
	for _, v := range values {
		if v != nil {
			n.api.ReleaseValue(v)
		}
	}
}

func (n *ortRuntime) output(name string, value ortPointer) (OutputTensor, error) {
	out := OutputTensor{Name: name}
	var info ortPointer
	if err := n.status(n.api.GetTensorTypeAndShape(value, &info)); err != nil {
		return out, err
	}
	defer n.api.ReleaseTensorTypeAndShapeInfo(info)

	var dims, count uintptr
	var kind int32
	if err := n.status(n.api.GetDimensionsCount(info, &dims)); err != nil {
		return out, err
	}
	if dims > 0 {
		out.Shape = make([]int64, dims)
		if err := n.status(n.api.GetDimensions(info, unsafe.SliceData(out.Shape), dims)); err != nil {
			return out, err
		}
	}
	if err := n.status(n.api.GetTensorShapeElementCount(info, &count)); err != nil {
		return out, err
	}
	if err := n.status(n.api.GetTensorElementType(info, &kind)); err != nil {
		return out, err
	}
	var data ortPointer
	if count != 0 {
		if err := n.status(n.api.GetTensorMutableData(value, &data)); err != nil {
			return out, err
		}
	}
	switch kind {
	case onnxFloat32:
		if count > 0 {
			out.Float32 = append([]float32(nil), unsafe.Slice((*float32)(data), count)...)
		}
	case onnxInt32:
		if count > 0 {
			out.Int32 = append([]int32(nil), unsafe.Slice((*int32)(data), count)...)
		}
	case onnxInt64:
		if count > 0 {
			out.Int64 = append([]int64(nil), unsafe.Slice((*int64)(data), count)...)
		}
	default:
		return out, fmt.Errorf("ocr: unsupported output tensor type %d for %q", kind, name)
	}
	return out, nil
}

func (n *ortRuntime) close() error {
	if n.cpu != nil && n.api.ReleaseMemoryInfo != nil {
		n.api.ReleaseMemoryInfo(n.cpu)
		n.cpu = nil
	}
	if n.env != nil && n.api.ReleaseEnv != nil {
		n.api.ReleaseEnv(n.env)
		n.env = nil
	}
	if n.libHandle != 0 {
		err := closeNativeORT(n.libHandle)
		n.libHandle = 0
		return err
	}
	return nil
}
