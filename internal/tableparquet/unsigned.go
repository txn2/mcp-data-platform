package tableparquet

import (
	"strings"

	"github.com/parquet-go/parquet-go/deprecated"
	"github.com/parquet-go/parquet-go/encoding/thrift"
	"github.com/parquet-go/parquet-go/format"

	"github.com/txn2/mcp-data-platform/internal/tabletype"
)

// An unsigned 32- or 64-bit integer has no declaration that reads back
// exactly, observed on Trino 453's Parquet reader. Declared BIGINT, a UINT32
// of 4294967295 reads as -1: the reader takes the physical INT32 as signed
// whatever the column says. A UINT64 declared DECIMAL(20,0), the only type
// wide enough, is refused outright ("Unsupported Trino column type
// (decimal(20,0)) for Parquet column ... INTEGER(64,false)"). A table over
// such a file reads a copy Widen writes, where each is stored as the type it
// is declared as (#3173).

// The bytes one value of an unsigned integer is stored in, and the fixed bytes
// of the DECIMAL(20,0) a 64-bit one is widened to.
const (
	uint32Bytes        = 4
	uint64Bytes        = 8
	widenedUint64Bytes = 9
	// uint64Digits is the digits of the largest unsigned 64-bit integer.
	uint64Digits = 20
)

// Unsigned is a column of a Parquet file that stores unsigned 32- or 64-bit
// integers, so a table over it reads a copy Widen writes. Column is the
// column's name as Columns declares it, and StoredAs what the file stores:
// "UINT32" for the column itself, or "UINT32 in stats.count" for a value
// inside it.
type Unsigned struct {
	Column   string
	StoredAs string
}

// unsignedWidth is the bytes an unsigned 32- or 64-bit integer field is
// stored in, or zero for any other field.
func unsignedWidth(el format.SchemaElement) int {
	lt := el.LogicalType.Value
	if lt == nil {
		lt = fromConverted(el)
	}
	it, ok := lt.(*format.IntType)
	if !ok || it.IsSigned {
		return 0
	}
	switch physical, _ := el.Type.Get(); {
	case physical == format.Int32 && it.BitWidth == bits32:
		return uint32Bytes
	case physical == format.Int64 && it.BitWidth == bits64:
		return uint64Bytes
	}
	return 0
}

// widenedType is the type an unsigned integer of a width is widened to.
func widenedType(width int) tabletype.Type {
	if width == uint32Bytes {
		return tabletype.Scalar(tabletype.Bigint)
	}
	return tabletype.DecimalOf(uint64Digits, 0)
}

// widenElement declares an unsigned field as the type Widen stores it as.
func widenElement(el *format.SchemaElement, width int) {
	el.LogicalType, el.ConvertedType = format.LogicalType{}, thrift.Null[deprecated.ConvertedType]{}
	if width == uint32Bytes {
		el.Type = thrift.New(format.Int64)
		return
	}
	el.Type, el.TypeLength = thrift.New(format.FixedLenByteArray), thrift.New[int32](widenedUint64Bytes)
	el.ConvertedType = thrift.New(deprecated.Decimal)
	el.Scale, el.Precision = thrift.New[int32](0), thrift.New[int32](uint64Digits)
	el.LogicalType = format.LogicalType{Value: &format.DecimalType{Precision: uint64Digits}}
}

// unsignedOf lists the columns of a schema that store unsigned 32- or 64-bit
// integers, at any depth.
func unsignedOf(root *node) []Unsigned {
	var out []Unsigned
	for _, child := range root.children {
		if stored := storedUnsigned(child, ""); len(stored) > 0 {
			out = append(out, Unsigned{Column: strings.ToLower(child.el.Name), StoredAs: strings.Join(stored, ", ")})
		}
	}
	return out
}

// storedUnsigned names each unsigned integer at or under a field, with where
// it is when that is not the column itself.
func storedUnsigned(n *node, parent string) []string {
	path := n.el.Name
	if parent != "" {
		path = parent + "." + path
	}
	if len(n.children) == 0 {
		width := unsignedWidth(n.el)
		if width == 0 {
			return nil
		}
		name := "UINT32"
		if width == uint64Bytes {
			name = "UINT64"
		}
		if parent != "" {
			name += " in " + path
		}
		return []string{name}
	}
	var out []string
	for _, child := range n.children {
		out = append(out, storedUnsigned(child, path)...)
	}
	return out
}
