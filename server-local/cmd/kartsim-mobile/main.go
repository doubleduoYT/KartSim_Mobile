// Command kartsim-mobile builds the optional in-process backend C ABI.
package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"sync"
	"unsafe"

	"kartsim-mobile/server-local/internal/embedded"
)

var mobile struct {
	sync.RWMutex
	engine *embedded.Engine
}

//export KartSimOpen
func KartSimOpen(directory *C.char) C.int {
	mobile.Lock()
	defer mobile.Unlock()
	if directory == nil || mobile.engine != nil {
		return 0
	}
	var err error
	mobile.engine, err = embedded.Open(C.GoString(directory))
	if err != nil {
		return 0
	}
	return 1
}

//export KartSimDispatch
func KartSimDispatch(input *C.char, length C.int) *C.char {
	if input == nil || length < 0 || length > 2<<20 {
		return nil
	}
	var request embedded.Request
	if err := json.Unmarshal(C.GoBytes(unsafe.Pointer(input), length), &request); err != nil {
		return nil
	}
	mobile.RLock()
	defer mobile.RUnlock()
	if mobile.engine == nil {
		return nil
	}
	data, err := json.Marshal(mobile.engine.Dispatch(request))
	if err != nil {
		return nil
	}
	return C.CString(string(data))
}

//export KartSimFree
func KartSimFree(output *C.char) {
	C.free(unsafe.Pointer(output))
}

//export KartSimClose
func KartSimClose() {
	mobile.Lock()
	defer mobile.Unlock()
	if mobile.engine != nil {
		mobile.engine.Close()
		mobile.engine = nil
	}
}

func main() {}
