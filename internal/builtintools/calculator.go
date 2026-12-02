package builtintools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/xBukoPie/Agent-Hub/internal/executionpolicy"
	"github.com/xBukoPie/Agent-Hub/internal/toolregistry"
)

const maxExpressionLength = 512

type calculatorInput struct {
	Expression string `json:"expression"`
}

type calculatorOutput struct {
	Expression string  `json:"expression"`
	Result     float64 `json:"result"`
}

// Register installs the deterministic, local-only calculator adapter.
// It performs no network, filesystem, process, or provider operations.
func Register(registry *toolregistry.Registry) error {
	return toolregistry.Register[calculatorInput, calculatorOutput](
		registry,
		toolregistry.Definition{
			ID:          "utility.calculator",
			Name:        "Calculator",
			Description: "Evaluate a basic arithmetic expression using numbers, parentheses, unary signs, addition, subtraction, multiplication, and division. Local deterministic operation; no network or external data.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"expression":{"type":"string","minLength":1,"maxLength":512}},"required":["expression"],"additionalProperties":false}`),
			Risk:        toolregistry.RiskReadOnly,
			EstimatedCost: &executionpolicy.CostLimit{
				Amount: 0,
				Unit:   "USD",
			},
			TimeoutMillis: 1000,
		},
		validateCalculatorInput,
		func(ctx context.Context, input calculatorInput) (calculatorOutput, error) {
			result, err := evaluate(ctx, input.Expression)
			if err != nil {
				return calculatorOutput{}, err
			}
			return calculatorOutput{Expression: strings.TrimSpace(input.Expression), Result: result}, nil
		},
	)
}

func validateCalculatorInput(input calculatorInput) error {
	if strings.TrimSpace(input.Expression) == "" {
		return errors.New("expression is required")
	}
	if len(input.Expression) > maxExpressionLength {
		return fmt.Errorf("expression must not exceed %d bytes", maxExpressionLength)
	}
	_, err := evaluate(context.Background(), input.Expression)
	return err
}

type expressionParser struct {
	ctx   context.Context
	input string
	pos   int
	depth int
}

func evaluate(ctx context.Context, expression string) (float64, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(expression) == 0 || len(expression) > maxExpressionLength {
		return 0, fmt.Errorf("expression must contain 1 to %d bytes", maxExpressionLength)
	}
	parser := expressionParser{ctx: ctx, input: expression}
	value, err := parser.parseExpression()
	if err != nil {
		return 0, err
	}
	if err := parser.checkContext(); err != nil {
		return 0, err
	}
	parser.skipWhitespace()
	if parser.pos != len(parser.input) {
		return 0, fmt.Errorf("unexpected character at position %d", parser.pos+1)
	}
	if !finite(value) {
		return 0, errors.New("expression result is outside the supported numeric range")
	}
	return value, nil
}

func (p *expressionParser) parseExpression() (float64, error) {
	value, err := p.parseTerm()
	if err != nil {
		return 0, err
	}
	for {
		if err := p.checkContext(); err != nil {
			return 0, err
		}
		p.skipWhitespace()
		if p.pos >= len(p.input) || (p.input[p.pos] != '+' && p.input[p.pos] != '-') {
			return value, nil
		}
		op := p.input[p.pos]
		p.pos++
		right, err := p.parseTerm()
		if err != nil {
			return 0, err
		}
		if op == '+' {
			value += right
		} else {
			value -= right
		}
		if !finite(value) {
			return 0, errors.New("expression result is outside the supported numeric range")
		}
	}
}

func (p *expressionParser) parseTerm() (float64, error) {
	value, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	for {
		if err := p.checkContext(); err != nil {
			return 0, err
		}
		p.skipWhitespace()
		if p.pos >= len(p.input) || (p.input[p.pos] != '*' && p.input[p.pos] != '/') {
			return value, nil
		}
		op := p.input[p.pos]
		p.pos++
		right, err := p.parseUnary()
		if err != nil {
			return 0, err
		}
		if op == '*' {
			value *= right
		} else {
			if right == 0 {
				return 0, errors.New("division by zero")
			}
			value /= right
		}
		if !finite(value) {
			return 0, errors.New("expression result is outside the supported numeric range")
		}
	}
}

func (p *expressionParser) parseUnary() (float64, error) {
	if err := p.checkContext(); err != nil {
		return 0, err
	}
	p.skipWhitespace()
	if p.pos < len(p.input) && (p.input[p.pos] == '+' || p.input[p.pos] == '-') {
		op := p.input[p.pos]
		p.pos++
		value, err := p.parseUnary()
		if err != nil {
			return 0, err
		}
		if op == '-' {
			value = -value
		}
		return value, nil
	}
	return p.parsePrimary()
}

func (p *expressionParser) parsePrimary() (float64, error) {
	if err := p.checkContext(); err != nil {
		return 0, err
	}
	p.skipWhitespace()
	if p.pos >= len(p.input) {
		return 0, errors.New("expected a number or parenthesized expression")
	}
	if p.input[p.pos] == '(' {
		p.depth++
		if p.depth > 64 {
			return 0, errors.New("expression nesting exceeds 64 levels")
		}
		p.pos++
		value, err := p.parseExpression()
		if err != nil {
			return 0, err
		}
		p.skipWhitespace()
		if p.pos >= len(p.input) || p.input[p.pos] != ')' {
			return 0, errors.New("missing closing parenthesis")
		}
		p.pos++
		p.depth--
		return value, nil
	}
	start := p.pos
	digits := 0
	for p.pos < len(p.input) && p.input[p.pos] >= '0' && p.input[p.pos] <= '9' {
		p.pos++
		digits++
	}
	if p.pos < len(p.input) && p.input[p.pos] == '.' {
		p.pos++
		for p.pos < len(p.input) && p.input[p.pos] >= '0' && p.input[p.pos] <= '9' {
			p.pos++
			digits++
		}
	}
	if digits == 0 {
		return 0, fmt.Errorf("expected a number at position %d", start+1)
	}
	number, err := strconv.ParseFloat(p.input[start:p.pos], 64)
	if err != nil || !finite(number) {
		return 0, fmt.Errorf("invalid or out-of-range number at position %d", start+1)
	}
	return number, nil
}

func (p *expressionParser) skipWhitespace() {
	for p.pos < len(p.input) {
		switch p.input[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *expressionParser) checkContext() error {
	select {
	case <-p.ctx.Done():
		return p.ctx.Err()
	default:
		return nil
	}
}

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
