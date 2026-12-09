package repoapi

import (
	"bytes"
	"encoding/xml"
	"io"
	"math"
	"path"
	"strconv"
	"strings"
)

const maxMarkdownSVGBytes = 256 << 10

func supportedRawImagePreview(name, purpose string) bool {
	switch purpose {
	case "markdown":
		return comparisonRasterMIME(name) != "" || strings.EqualFold(path.Ext(name), ".svg")
	case "raster":
		return comparisonRasterMIME(name) != ""
	default:
		_, ok := imageContentTypes[strings.ToLower(path.Ext(name))]
		return ok
	}
}

func rawPreviewByteLimit(name, purpose string) int64 {
	if purpose == "markdown" && strings.EqualFold(path.Ext(name), ".svg") {
		return maxMarkdownSVGBytes
	}
	return maxRasterPreviewBytes
}

const svgNamespace = "http://www.w3.org/2000/svg"

// passiveMarkdownSVG recognizes a small, passive vector format, not arbitrary
// SVG. A rejected file remains available through the ordinary raw file route.
func passiveMarkdownSVG(r io.Reader) bool {
	data, err := io.ReadAll(io.LimitReader(r, maxMarkdownSVGBytes+1))
	if err != nil || len(data) > maxMarkdownSVGBytes {
		return false
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	var stack []xml.Name
	elements := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			return elements > 0 && len(stack) == 0
		}
		if err != nil {
			return false
		}
		switch token := token.(type) {
		case xml.StartElement:
			root := elements == 0
			elements++
			if elements > 512 || len(stack) >= 20 || len(token.Attr) > 32 || token.Name.Space != svgNamespace {
				return false
			}
			if root {
				if token.Name.Local != "svg" {
					return false
				}
			} else {
				if len(stack) == 0 {
					return false
				}
				switch token.Name.Local {
				case "g", "title", "desc", "rect", "circle", "ellipse", "line", "polyline", "polygon", "path", "text", "tspan":
				default:
					return false
				}
			}
			seen := make(map[string]bool, len(token.Attr))
			for _, attr := range token.Attr {
				name := attr.Name.Local
				if attr.Name.Space != "" || seen[name] || !passiveSVGAttribute(name, attr.Value, root) {
					return false
				}
				seen[name] = true
			}
			if root && (!seen["xmlns"] || !seen["viewBox"]) {
				return false
			}
			stack = append(stack, token.Name)
		case xml.EndElement:
			if len(stack) == 0 || token.Name != stack[len(stack)-1] {
				return false
			}
			stack = stack[:len(stack)-1]
		case xml.CharData:
			if strings.TrimSpace(string(token)) == "" {
				continue
			}
			if len(stack) == 0 {
				return false
			}
			switch stack[len(stack)-1].Local {
			case "text", "tspan", "title", "desc":
			default:
				return false
			}
		case xml.Comment:
			// Comments have no impact on the rendered image.
		default:
			// No declarations, entities, or processing instructions.
			return false
		}
	}
}

func passiveSVGAttribute(name, value string, root bool) bool {
	switch name {
	case "xmlns":
		return root && value == svgNamespace
	case "viewBox":
		fields := strings.Fields(strings.ReplaceAll(value, ",", " "))
		if !root || len(fields) != 4 {
			return false
		}
		for index, field := range fields {
			if !boundedSVGNumber(field, index >= 2) {
				return false
			}
		}
		return true
	case "x", "y", "x1", "x2", "y1", "y2", "cx", "cy":
		return boundedSVGNumber(value, false)
	case "width", "height", "r", "rx", "ry", "stroke-width", "font-size":
		return boundedSVGNumber(value, true)
	case "d":
		return len(value) <= 16384 && svgCharacters(value, "0123456789 .,+-\t\r\nEeMmZzLlHhVvCcSsQqTtAa")
	case "points":
		return len(value) <= 16384 && svgCharacters(value, "0123456789 .,+-\t\r\nEe")
	case "fill", "stroke":
		switch value {
		case "none", "transparent", "currentColor":
			return true
		}
		switch len(value) {
		case 4, 5, 7, 9:
			return value[0] == '#' && svgCharacters(value[1:], "0123456789abcdefABCDEF")
		}
	case "stroke-linecap":
		return value == "round" || value == "butt" || value == "square"
	case "stroke-linejoin":
		return value == "round" || value == "bevel" || value == "miter"
	case "font-family", "id", "aria-labelledby":
		return len(value) <= 128 && svgCharacters(value, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789 _-,")
	case "font-weight":
		switch value {
		case "normal", "bold", "100", "200", "300", "400", "500", "600", "700", "800", "900":
			return true
		}
	case "text-anchor":
		return value == "start" || value == "middle" || value == "end"
	case "role":
		return value == "img"
	}
	return false
}

func boundedSVGNumber(value string, positive bool) bool {
	if len(value) > 24 || !svgCharacters(value, "0123456789.+-Ee") {
		return false
	}
	number, err := strconv.ParseFloat(value, 64)
	return err == nil && math.Abs(number) <= 8192 && (!positive || number > 0)
}

func svgCharacters(value, allowed string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if !strings.ContainsRune(allowed, r) {
			return false
		}
	}
	return true
}
