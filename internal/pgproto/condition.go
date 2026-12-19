package pgproto

// Condition is the condition name of sqlstate, "" for one not listed.
func Condition(sqlstate string) string { return conditionNames[sqlstate] }

// conditionNames are the condition names of the SQLSTATEs a caller most often
// meets, as PostgreSQL's errcodes appendix spells them.
var conditionNames = map[string]string{
	"23502": "not_null_violation",
	"23503": "foreign_key_violation",
	"23505": "unique_violation",
	"23514": "check_violation",
	"23P01": "exclusion_violation",
	"22001": "string_data_right_truncation",
	"22003": "numeric_value_out_of_range",
	"22007": "invalid_datetime_format",
	"22008": "datetime_field_overflow",
	"22012": "division_by_zero",
	"22P02": "invalid_text_representation",
	"25006": "read_only_sql_transaction",
	"2BP01": "dependent_objects_still_exist",
	"3F000": "invalid_schema_name",
	"40001": "serialization_failure",
	"40P01": "deadlock_detected",
	"42501": "insufficient_privilege",
	"42601": "syntax_error",
	"42701": "duplicate_column",
	"42703": "undefined_column",
	"42704": "undefined_object",
	"42710": "duplicate_object",
	"42723": "duplicate_function",
	"42883": "undefined_function",
	"42P01": "undefined_table",
	"42P02": "undefined_parameter",
	"42P06": "duplicate_schema",
	"42P07": "duplicate_table",
	"42P16": "invalid_table_definition",
	"42P17": "invalid_object_definition",
	"42804": "datatype_mismatch",
	"55P03": "lock_not_available",
	"57014": "query_canceled",
	"08P01": "protocol_violation",
	"0A000": "feature_not_supported",
}
