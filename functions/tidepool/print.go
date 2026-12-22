package tidepool

import (
	"fmt"
	"reflect"
	"time"
)

const (
	maxPrintDepth  = 1000
	maxPrintValues = 1 << 20
)

// CheckPrint panics for values fmt can't print. A map or slice that holds
// itself would overflow the stack, which ends the whole server, and one that
// repeats another many times over would fill its memory.
func CheckPrint(args ...any) {
	c := printCheck{left: maxPrintValues}
	for _, arg := range args {
		v := reflect.ValueOf(arg)
		if v.Kind() == reflect.Pointer {
			v = v.Elem() // fmt follows only the outermost pointer
		}
		c.check(v, 0)
	}
}

// CheckMarshal is CheckPrint for encoders that follow every pointer.
func CheckMarshal(v any) {
	c := printCheck{left: maxPrintValues, pointers: true}
	c.check(reflect.ValueOf(v), 0)
}

// PanicText returns what a function panicked with as text. The interpreter
// wraps the value in a reflect.Value.
func PanicText(v any) (text string) {
	defer func() {
		if recover() != nil {
			text = "a value that is too large to print"
		}
	}()
	if rv, ok := v.(reflect.Value); ok && rv.IsValid() && rv.CanInterface() {
		v = rv.Interface()
	}
	CheckPrint(v)
	return fmt.Sprint(v)
}

type printCheck struct {
	left     int
	pointers bool
}

func (c *printCheck) check(v reflect.Value, depth int) {
	c.left--
	if depth > maxPrintDepth || c.left < 0 {
		panic("this value holds itself, or is too large to print")
	}
	switch v.Kind() {
	case reflect.Interface:
		c.check(v.Elem(), depth+1)
	case reflect.Pointer:
		if c.pointers {
			c.check(v.Elem(), depth+1)
		}
	case reflect.Map:
		for key, value := range v.Seq2() {
			c.check(key, depth+1)
			c.check(value, depth+1)
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			return
		}
		for i := range v.NumField() {
			c.check(v.Field(i), depth+1)
		}
	case reflect.Slice, reflect.Array:
		switch v.Type().Elem().Kind() {
		case reflect.Interface, reflect.Pointer, reflect.Map, reflect.Struct, reflect.Slice, reflect.Array:
			for i := range v.Len() {
				c.check(v.Index(i), depth+1)
			}
		}
	}
}
