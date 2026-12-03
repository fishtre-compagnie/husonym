// Package transformercaps says what each system transformer is honestly capable of, and ranks
// the transformers a column takes from it.
//
// A capability is read from the transformer's code and its catalogue config, never assumed:
// the categories of data it writes a realistic value for, the language of its values when
// they have one, and the guarantees its code provides. The data types a transformer writes
// are not repeated here: they are the catalogue's (see catalog.Transformers).
//
// The ranking (see Rank) is the single source of the transformer the product suggests for a
// column: piidetect suggests its first candidate, and GetTransformerSuggestions returns the
// whole ranking.
package transformercaps

import (
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"google.golang.org/protobuf/proto"
)

// Capability is what a transformer does with the column it is mapped on, under a config.
type Capability struct {
	// Categories are the data categories, as piidetect names them, the transformer writes a
	// realistic value for. Empty, it writes any value of its types: it is generic.
	Categories []string
	// Locale is the language of the values it writes, as a BCP 47 tag, when they have one.
	Locale string
	// DataTypes, when set, narrows the types the catalogue says the transformer takes to the
	// ones it is safe on.
	DataTypes []mgmtv1alpha1.TransformerDataType

	// Passthrough copies the source value as it is.
	Passthrough bool
	// WritesNull writes NULL whatever the source value.
	WritesNull bool
	// WritesDefault writes nothing: the destination computes the column's default.
	WritesDefault bool

	// KeepsFormat keeps the shape of the value it replaces: its length, and where its
	// letters, its digits and its signs are.
	KeepsFormat bool
	// KeepsLength keeps the length of the value it replaces.
	KeepsLength bool
	// ValidCheckDigit writes values whose check digit is valid (Luhn).
	ValidCheckDigit bool
	// Unique gives distinct outputs to distinct inputs, or draws values that do not repeat
	// (a UUID v4): it can fill a unique column.
	Unique bool
	// Deterministic gives equal outputs to equal inputs whatever the engine that runs the
	// job. Athanor makes many more transformers consistent under the account's key (see
	// worker/pkg/athanor/runner/deterministic.go), but it is opted into per job: a
	// suggestion made for any job counts only what holds on Benthos too.
	Deterministic bool
	// Seedable takes a seed, which makes its outputs the same from one run to the next.
	Seedable bool

	// WideInteger writes integers of ten digits or more, which only a 64-bit integer column
	// holds.
	WideInteger bool
	// FixedLength is the length of every value it writes, when it writes them so whatever
	// the column. 0 when it fits its values to the column (the builder hands it the column's
	// length as max_length), keeps the source's length, or writes no text.
	FixedLength int32

	// Manual is a transformer that does nothing of use until someone writes its config for
	// the column: code, or a list of values. It is never suggested on its own.
	Manual bool
}

// WritesValue says whether the transformer writes a value of its own.
func (c *Capability) WritesValue() bool {
	return !c.WritesNull && !c.WritesDefault
}

// The locales of the generators. The datasets of first names, last names, cities, states,
// zip codes and addresses are American (worker/pkg/benthos/transformers/data-sets).
const (
	english   = "en"
	americanE = "en-US"
)

// capabilities holds, for each system transformer, what it does under the config the
// catalogue starts it with. ForConfig adjusts what depends on the config.
//
// A transformer that is not here is never suggested (see SystemCandidates).
var capabilities = map[mgmtv1alpha1.TransformerSource]Capability{
	// Passthrough copies the source: its values keep every property of the source's.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_PASSTHROUGH: {
		Passthrough: true, KeepsFormat: true, KeepsLength: true, Unique: true, Deterministic: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_NULL: {WritesNull: true, Deterministic: true},
	// The destination computes the default; with no default it writes NULL.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_DEFAULT: {WritesDefault: true},

	// Code and lists written for the column.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_JAVASCRIPT: {Manual: true},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_JAVASCRIPT:  {Manual: true},
	// A template of other columns, which someone writes for the column. Its values are distinct
	// when its config says so (ForConfig).
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_COMPOSE_COLUMNS: {Manual: true},
	// The catalogue starts it with placeholder values (value1,value2).
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_CATEGORICAL: {Manual: true, Seedable: true},
	// Free text sent to the anonymization service, with the entities and anonymizers chosen
	// for it.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_PII_TEXT: {Manual: true},

	// The default email type is uuidv4: the local part is a UUID, which does not repeat.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_EMAIL: {
		Categories: []string{"email"}, Unique: true, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_EMAIL: {
		Categories: []string{"email"}, Unique: true, Seedable: true,
	},

	// Phone numbers carry no language: a generated one is digits, an E.164 one carries the
	// country code it draws.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_STRING_PHONE_NUMBER: {
		Categories: []string{"phone_number"}, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_E164_PHONE_NUMBER: {
		Categories: []string{"phone_number"}, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_E164_PHONE_NUMBER: {
		Categories: []string{"phone_number"}, Seedable: true,
	},
	// With preserve_format, which the catalogue sets, it keeps the prefix, the separators and
	// the length of the number, and permutes its other digits under the account's
	// consistency key on both engines: two distinct numbers never give the same output, and
	// the same number always gives the same one. The builder turns preserve_format off when
	// the account has no key.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_PHONE_NUMBER: {
		Categories: []string{"phone_number"}, KeepsFormat: true, KeepsLength: true, Unique: true, Deterministic: true,
	},
	// Ten digits by default: a number only a bigint holds.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_INT64_PHONE_NUMBER: {
		Categories: []string{"phone_number"}, WideInteger: true, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_INT64_PHONE_NUMBER: {
		Categories: []string{"phone_number"}, WideInteger: true, Seedable: true,
	},

	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_FIRST_NAME: {
		Categories: []string{"person_first_name"}, Locale: americanE, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_FIRST_NAME: {
		Categories: []string{"person_first_name"}, Locale: americanE, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_LAST_NAME: {
		Categories: []string{"person_last_name"}, Locale: americanE, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_LAST_NAME: {
		Categories: []string{"person_last_name"}, Locale: americanE, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_FULL_NAME: {
		Categories: []string{"person_full_name"}, Locale: americanE, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_FULL_NAME: {
		Categories: []string{"person_full_name"}, Locale: americanE, Seedable: true,
	},
	// An initial followed by a last name of the American dataset.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_USERNAME: {
		Categories: []string{"username"}, Locale: americanE, Seedable: true,
	},
	// female, male, undefined, nonbinary: English words.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_GENDER: {
		Categories: []string{"gender"}, Locale: english, Seedable: true,
	},
	// No rule reports the name of a company: it is never suggested from a finding.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_BUSINESS_NAME: {
		Categories: []string{"business_name"}, Locale: english, Seedable: true,
	},

	// Real American addresses, whole, and their street line.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_FULL_ADDRESS: {
		Categories: []string{"street_address"}, Locale: americanE, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_STREET_ADDRESS: {
		Categories: []string{"street_address"}, Locale: americanE, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_CITY: {
		Categories: []string{"city"}, Locale: americanE, Seedable: true,
	},
	// A two-letter code of an American state by default.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_STATE: {
		Categories: []string{"state"}, Locale: americanE, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_ZIPCODE: {
		Categories: []string{"postal_code"}, Locale: americanE, Seedable: true,
	},
	// A two-letter ISO code by default: it belongs to no language.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_COUNTRY: {
		Categories: []string{"country"}, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_IP_ADDRESS: {
		Categories: []string{"ip_address"}, Seedable: true,
	},
	// An American social security number, xxx-xx-xxxx. The name rules file a French NIR
	// under ssn and the content checks under nir: it stands for both, with neither the
	// format nor the key of a NIR.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_SSN: {
		Categories: []string{"ssn", "nir"}, Locale: americanE, Seedable: true,
	},
	// Sixteen digits, valid by Luhn as the catalogue configures it: an integer only a
	// bigint holds.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_CARD_NUMBER: {
		Categories: []string{"credit_card"}, ValidCheckDigit: true, WideInteger: true, Seedable: true,
	},

	// Generic text. The scramble draws each character again in its class — a letter for a
	// letter, a digit for a digit, a sign for a sign — and keeps the length.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_CHARACTER_SCRAMBLE: {
		KeepsFormat: true, KeepsLength: true, Seedable: true,
	},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_STRING:       {Seedable: true},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_RANDOM_STRING: {Seedable: true},
	// The hash of a fresh UUID: 64 hexadecimal characters that do not repeat.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_SHA256HASH: {Unique: true, FixedLength: 64},

	// Identifiers. A UUID v4 with its hyphens is 36 characters.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_UUID: {Unique: true, FixedLength: 36},
	// A UUID v5 of the source UUID and a random draw. A value that is not a UUID is kept as
	// it is: the catalogue offers it on text too, but only a uuid column is sure to hold
	// nothing else.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_UUID: {
		DataTypes: []mgmtv1alpha1.TransformerDataType{mgmtv1alpha1.TransformerDataType_TRANSFORMER_DATA_TYPE_UUID},
		Unique:    true, Seedable: true,
	},

	// Numbers, moments and booleans of any datum.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_INT64:    {Seedable: true},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_INT64:   {Seedable: true},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_FLOAT64:  {Seedable: true},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_FLOAT64: {Seedable: true},
	// A moment of the past as seconds since 1970: ten digits, below 2^31 until 2038.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_UNIXTIMESTAMP: {Seedable: true},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_UTCTIMESTAMP:  {Seedable: true},
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_BOOL:          {Seedable: true},
	// Integers numbered again from blocks of identities: distinct inputs keep distinct
	// outputs.
	mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_SCRAMBLE_IDENTITY: {Unique: true},
}

// Of returns the capability of a system transformer under its catalogue config. False for a
// source that has none.
func Of(source mgmtv1alpha1.TransformerSource) (Capability, bool) {
	c, ok := capabilities[source]
	if !ok {
		return Capability{}, false
	}
	c.Categories = append([]string(nil), c.Categories...)
	return c, true
}

// ForConfig returns the capability of a system transformer under a config of its own: the
// guarantees that hang on an option follow the option. A nil config is the catalogue's.
func ForConfig(source mgmtv1alpha1.TransformerSource, config *mgmtv1alpha1.TransformerConfig) (Capability, bool) {
	c, ok := Of(source)
	if !ok || config == nil {
		return c, ok
	}
	switch {
	case config.GetComposeColumnsConfig() != nil:
		c.Unique = config.GetComposeColumnsConfig().GetUnique()
	case config.GetTransformPhoneNumberConfig() != nil:
		phone := config.GetTransformPhoneNumberConfig()
		kept := phone.GetPreserveFormat()
		c.KeepsFormat, c.Unique, c.Deterministic = kept, kept, kept
		c.KeepsLength = kept || phone.GetPreserveLength()
		// Without preserve_format it is the random transformer, which takes a seed.
		c.Seedable = !kept
	case config.GetTransformEmailConfig() != nil:
		email := config.GetTransformEmailConfig()
		c.KeepsLength = email.GetPreserveLength()
		c.Unique = isUuidEmail(email.GetEmailType())
	case config.GetGenerateEmailConfig() != nil:
		c.Unique = isUuidEmail(config.GetGenerateEmailConfig().GetEmailType())
	case config.GetTransformFirstNameConfig() != nil:
		c.KeepsLength = config.GetTransformFirstNameConfig().GetPreserveLength()
	case config.GetTransformLastNameConfig() != nil:
		c.KeepsLength = config.GetTransformLastNameConfig().GetPreserveLength()
	case config.GetTransformFullNameConfig() != nil:
		c.KeepsLength = config.GetTransformFullNameConfig().GetPreserveLength()
	case config.GetTransformStringConfig() != nil:
		c.KeepsLength = config.GetTransformStringConfig().GetPreserveLength()
	case config.GetTransformE164PhoneNumberConfig() != nil:
		c.KeepsLength = config.GetTransformE164PhoneNumberConfig().GetPreserveLength()
	case config.GetTransformInt64PhoneNumberConfig() != nil:
		c.KeepsLength = config.GetTransformInt64PhoneNumberConfig().GetPreserveLength()
	case config.GetGenerateCardNumberConfig() != nil:
		c.ValidCheckDigit = config.GetGenerateCardNumberConfig().GetValidLuhn()
	case config.GetGenerateUuidConfig() != nil:
		// Without hyphens, 32 characters; the catalogue and an unset option keep them.
		if hyphens := config.GetGenerateUuidConfig().IncludeHyphens; hyphens != nil && !*hyphens {
			c.FixedLength = 32
		}
	case config.GetGenerateCountryConfig() != nil:
		// The full name of a country is English; its code is a code.
		if config.GetGenerateCountryConfig().GetGenerateFullName() {
			c.Locale = english
		}
	}
	return c, true
}

// isUuidEmail says whether an email type draws its local part from a UUID, which the
// generator does for uuidv4 and when no type is given.
func isUuidEmail(emailType mgmtv1alpha1.GenerateEmailType) bool {
	return emailType == mgmtv1alpha1.GenerateEmailType_GENERATE_EMAIL_TYPE_UUID_V4 ||
		emailType == mgmtv1alpha1.GenerateEmailType_GENERATE_EMAIL_TYPE_UNSPECIFIED
}

// categoriesWithCheckDigit are the categories whose values carry a check digit: a card
// number (Luhn), an IBAN (mod 97), a NIR (mod 97), a SIRET (Luhn).
var categoriesWithCheckDigit = map[string]bool{
	"credit_card": true, "iban": true, "nir": true, "siret": true,
}

// HasCheckDigit says whether the values of a category carry a check digit.
func HasCheckDigit(category string) bool {
	return categoriesWithCheckDigit[category]
}

// Guarantees lists what the capability guarantees of the values it writes, in the order of
// the TransformerGuarantee enum.
func (c *Capability) Guarantees() []mgmtv1alpha1.TransformerGuarantee {
	var out []mgmtv1alpha1.TransformerGuarantee
	if c.KeepsFormat {
		out = append(out, mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_KEEPS_FORMAT)
	}
	if c.KeepsLength {
		out = append(out, mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_KEEPS_LENGTH)
	}
	if c.Unique {
		out = append(out, mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_UNIQUE)
	}
	if c.Deterministic {
		out = append(out, mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_DETERMINISTIC)
	}
	if c.ValidCheckDigit {
		out = append(out, mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_VALID_CHECK_DIGIT)
	}
	return out
}

// ToDto is the capability as the API shows it.
func (c *Capability) ToDto() *mgmtv1alpha1.TransformerCapabilities {
	return &mgmtv1alpha1.TransformerCapabilities{
		Categories: append([]string{}, c.Categories...),
		Locale:     c.Locale,
		Guarantees: c.Guarantees(),
	}
}

// WithCapabilities returns copies of the system transformers, each with its capabilities
// under the config it carries. The transformers given are left as they are: the catalogue
// shares them.
func WithCapabilities(transformers []*mgmtv1alpha1.SystemTransformer) []*mgmtv1alpha1.SystemTransformer {
	out := make([]*mgmtv1alpha1.SystemTransformer, 0, len(transformers))
	for _, transformer := range transformers {
		out = append(out, SystemWithCapabilities(transformer))
	}
	return out
}

// SystemWithCapabilities returns a copy of a system transformer with its capabilities under
// the config it carries; unset for a transformer that has none.
func SystemWithCapabilities(transformer *mgmtv1alpha1.SystemTransformer) *mgmtv1alpha1.SystemTransformer {
	clone := proto.Clone(transformer).(*mgmtv1alpha1.SystemTransformer)
	if capability, ok := ForConfig(transformer.GetSource(), transformer.GetConfig()); ok {
		clone.Capabilities = capability.ToDto()
	}
	return clone
}

// UserDefinedCapabilities is what a user-defined transformer is capable of, as the ranking
// sees it (see UserDefinedCandidate); nil when its system transformer has no capability.
func UserDefinedCapabilities(transformer *mgmtv1alpha1.UserDefinedTransformer) *mgmtv1alpha1.TransformerCapabilities {
	candidate, ok := UserDefinedCandidate(transformer)
	if !ok {
		return nil
	}
	return candidate.Capability.ToDto()
}
