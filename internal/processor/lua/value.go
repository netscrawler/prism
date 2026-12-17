package lua

import (
	"reflect"
	"strings"
	"time"

	luaEngine "github.com/yuin/gopher-lua"
)

// goValueToLua преобразует значения Go в скалярные или табличные значения Lua.
func goValueToLua(ls *luaEngine.LState, v any) luaEngine.LValue {
	if v == nil {
		return luaEngine.LNil
	}

	switch x := v.(type) {
	case time.Time:
		return luaEngine.LNumber(x.Unix())
	case string:
		return luaEngine.LString(x)
	case bool:
		return luaEngine.LBool(x)

	case int:
		return luaEngine.LNumber(x)
	case int8:
		return luaEngine.LNumber(x)
	case int16:
		return luaEngine.LNumber(x)
	case int32:
		return luaEngine.LNumber(x)
	case int64:
		return luaEngine.LNumber(x)

	case uint:
		return luaEngine.LNumber(x)
	case uint8:
		return luaEngine.LNumber(x)
	case uint16:
		return luaEngine.LNumber(x)
	case uint32:
		return luaEngine.LNumber(x)
	case uint64:
		return luaEngine.LNumber(x)

	case float32:
		return luaEngine.LNumber(x)
	case float64:
		return luaEngine.LNumber(x)

	case map[string]any:
		t := ls.NewTable()

		for k, v := range x {
			t.RawSetString(k, goValueToLua(ls, v))
		}

		return t

	case []any:
		t := ls.NewTable()

		for _, v := range x {
			t.Append(goValueToLua(ls, v))
		}

		return t

	default:
		return reflectToLua(ls, x)
	}
}

// reflectToLua преобразует указатели, структуры, срезы и карты со строковыми ключами в Lua.
func reflectToLua(ls *luaEngine.LState, v any) luaEngine.LValue {
	rv := reflect.ValueOf(v)

	// pointer
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return luaEngine.LNil
		}

		return reflectToLua(ls, rv.Elem().Interface())
	}

	switch rv.Kind() {
	case reflect.Struct:
		t := ls.NewTable()
		rt := rv.Type()

		for i := range rv.NumField() {
			field := rt.Field(i)

			if field.PkgPath != "" {
				continue
			}

			key := field.Name
			if tag := field.Tag.Get("json"); tag != "" && tag != "-" {
				key = strings.Split(tag, ",")[0]
			}

			t.RawSetString(
				key,
				goValueToLua(ls, rv.Field(i).Interface()),
			)
		}

		return t

	case reflect.Slice, reflect.Array:
		t := ls.NewTable()

		for i := range rv.Len() {
			t.Append(goValueToLua(ls, rv.Index(i).Interface()))
		}

		return t

	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return luaEngine.LNil
		}

		t := ls.NewTable()

		for _, key := range rv.MapKeys() {
			t.RawSetString(
				key.String(),
				goValueToLua(ls, rv.MapIndex(key).Interface()),
			)
		}

		return t

	default:
		return luaEngine.LNil
	}
}
