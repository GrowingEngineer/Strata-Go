package service

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/expr-lang/expr"
	"strata/pkg/errcode"
)

// ConditionEvalTimeout 是单个条件表达式的最大求值时长，超时即失败（不静默走默认分支）。 | ConditionEvalTimeout is the maximum evaluation duration for a single condition expression; timeout results in failure (does not silently go to the default branch).
const ConditionEvalTimeout = 100 * time.Millisecond

// maxConditionLength 限制单条表达式长度，避免超长表达式拖慢编译。 | maxConditionLength limits the length of a single expression to avoid overly long expressions slowing down compilation.
const maxConditionLength = 512

// builtinVars 是条件表达式可用的内置变量白名单。 | builtinVars is a built-in variable whitelist available for conditional expressions.
var builtinVars = map[string]struct{}{
	"initiator_id": {},
	"org_id":       {},
	"tenant_id":    {},
	"proc_key":     {},
	"biz_type":     {},
	"business_key": {},
}

// safeFunctions 是条件表达式允许调用的函数白名单。 | safeFunctions is a whitelist of functions allowed to be called in conditional expressions.
var safeFunctions = map[string]struct{}{
	"len":        {},
	"int":        {},
	"float":      {},
	"string":     {},
	"min":        {},
	"max":        {},
	"abs":        {},
	"contains":   {},
	"startsWith": {},
	"endsWith":   {},
	"matches":    {},
	"all":        {},
	"any":        {},
	"none":       {},
	"one":        {},
	"count":      {},
	"has":        {},
}

// safeKeywords 是语言关键字与字面量，不参与变量白名单校验。 | safeKeywords are language keywords and literals that do not participate in variable whitelist validation.
var safeKeywords = map[string]struct{}{
	"and": {}, "or": {}, "not": {}, "in": {}, "true": {}, "false": {}, "nil": {},
}

// conditionCharPattern 是允许出现的字符集（白名单），反引号、管道、分号等一律拒绝。 | conditionCharPattern is the allowed character set (whitelist); backquotes, pipes, semicolons, etc. are all rejected.
var conditionCharPattern = regexp.MustCompile(`^[A-Za-z0-9_\s\.\[\]"'<>=!&|()+\-*/%,]+$`)

// identifierPattern 用于提取表达式中的标识符。 | identifierPattern is used to extract identifiers from expressions.
var identifierPattern = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

// stringLiteralPattern 用于剥离字符串字面量，避免把字面量内容误判为标识符。 | stringLiteralPattern is used to strip string literals to avoid misinterpreting literal content as identifiers.
var stringLiteralPattern = regexp.MustCompile(`"([^"\\]|\\.)*"|'([^'\\]|\\.)*'`)

// ValidateCondition 校验条件表达式：长度、字符集白名单、函数白名单、变量白名单与语法/类型。 | ValidateCondition validates condition expressions: length, character set whitelist, function whitelist, variable whitelist, and syntax/type.
// allowedVars 为运行期可用的变量集合（表单字段名），与内置变量合并后作为变量白名单。 | allowedVars is a collection of variables available at runtime (form field names), merged with built-in variables to serve as a variable whitelist.
func ValidateCondition(source string, allowedVars map[string]struct{}) error {
	src := strings.TrimSpace(source)
	if src == "" {
		return errcode.New(errcode.CodeInvalidArgument, "condition expression cannot be empty")
	}
	if len(src) > maxConditionLength {
		return errcode.Newf(errcode.CodeInvalidArgument, "condition expression length must not exceed %d", maxConditionLength)
	}
	if !conditionCharPattern.MatchString(src) {
		return errcode.Newf(errcode.CodeInvalidArgument, "condition expression contains invalid characters: %s", src)
	}

	// 剥离字符串字面量后校验标识符与函数调用。 | After stripping string literals, verify identifiers and function calls.
	stripped := stringLiteralPattern.ReplaceAllString(src, `""`)
	identifiers := rootIdentifiers(stripped)
	for _, ident := range identifiers {
		if _, ok := safeKeywords[ident]; ok {
			continue
		}
		if _, ok := safeFunctions[ident]; ok {
			continue
		}
		if _, ok := builtinVars[ident]; ok {
			continue
		}
		if _, ok := allowedVars[ident]; ok {
			continue
		}
		return errcode.Newf(errcode.CodeInvalidArgument,
			"condition expression references undeclared variable %q (available variables: form fields, built-in variables initiator_id/org_id/tenant_id/proc_key/biz_type/business_key)", ident)
	}

	// 语法与结果类型校验：必须能编译为布尔表达式。 | Syntax and result type validation: must compile to a boolean expression.
	probe := probeEnv(allowedVars)
	if _, err := expr.Compile(src, expr.Env(probe), expr.AsBool(), expr.AllowUndefinedVariables()); err != nil {
		return errcode.Newf(errcode.CodeInvalidArgument, "condition expression syntax error or result is not boolean: %v", err)
	}
	return nil
}

// rootIdentifiers 提取表达式中的根标识符：点号后的成员字段名（如 ai_risk.level 中的 level）不作为独立变量校验。 | rootIdentifiers extracts root identifiers from an expression: member field names after a dot (such as level in ai_risk.level) are not validated as standalone variables.
func rootIdentifiers(stripped string) []string {
	matches := identifierPattern.FindAllStringIndex(stripped, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		i := m[0] - 1
		for i >= 0 && (stripped[i] == ' ' || stripped[i] == '\t' || stripped[i] == '\n' || stripped[i] == '\r') {
			i--
		}
		if i >= 0 && stripped[i] == '.' {
			continue
		}
		out = append(out, stripped[m[0]:m[1]])
	}
	return out
}

// EvalCondition 在超时保护下对条件表达式求值。求值失败或超时都返回错误，由调用方中止推进。 | EvalCondition evaluates condition expressions under timeout protection. Evaluation failure or timeout returns an error for the caller to abort progression.
func EvalCondition(ctx context.Context, source string, env map[string]any) (bool, error) {
	src := strings.TrimSpace(source)
	if src == "" {
		return false, errcode.New(errcode.CodeInvalidArgument, "condition expression cannot be empty")
	}
	if env == nil {
		env = map[string]any{}
	}
	program, err := expr.Compile(src, expr.Env(env), expr.AsBool(), expr.AllowUndefinedVariables())
	if err != nil {
		return false, errcode.Newf(errcode.CodeFailedPrecondition, "condition expression compilation failed: %v", err)
	}

	type outcome struct {
		value bool
		err   error
	}
	done := make(chan outcome, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- outcome{err: fmt.Errorf("condition evaluation panic: %v", p)}
			}
		}()
		out, runErr := expr.Run(program, env)
		if runErr != nil {
			done <- outcome{err: runErr}
			return
		}
		value, ok := out.(bool)
		if !ok {
			done <- outcome{err: fmt.Errorf("condition evaluation result is not boolean: %T", out)}
			return
		}
		done <- outcome{value: value}
	}()

	timer := time.NewTimer(ConditionEvalTimeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false, errcode.New(errcode.CodeFailedPrecondition, "condition evaluation was canceled")
	case <-timer.C:
		return false, errcode.Newf(errcode.CodeFailedPrecondition,
			"condition expression evaluation timed out (%s): %s", ConditionEvalTimeout, src)
	case got := <-done:
		if got.err != nil {
			return false, errcode.Newf(errcode.CodeFailedPrecondition, "condition expression evaluation failed: %v", got.err)
		}
		return got.value, nil
	}
}

// probeEnv 构造用于编译期校验的宽松环境，字段类型统一为 any 以便接受任意比较写法。 | probeEnv constructs a relaxed environment for compile-time verification, with field types unified as any to accept arbitrary comparison syntax.
func probeEnv(allowedVars map[string]struct{}) map[string]any {
	// 编译期只做语法与类型形态校验，变量是否存在已由标识符白名单保证， | During compile time, only syntax and type morphology checks are performed; whether variables exist is confirmed by identifier whitelisting,
	// 这里使用 Dynamic 环境让任意比较写法都可以通过编译，运行期再取真实值。 | Here, the Dynamic environment allows any comparison syntax to pass compilation, and the actual value is taken at runtime.
	return map[string]any{}
}

// ConditionVars 返回表达式可引用的非内置变量名集合，来源为表单 schema 的顶层字段。 | ConditionVars returns the set of non-built-in variable names that an expression can reference, originating from the top-level fields of the form schema.
func ConditionVars(schema *FormSchema) map[string]struct{} {
	vars := make(map[string]struct{}, len(builtinVars))
	for key := range builtinVars {
		vars[key] = struct{}{}
	}
	if schema != nil {
		for key := range schema.Properties {
			vars[key] = struct{}{}
		}
	}
	return vars
}
