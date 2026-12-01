package transformercaps

import (
	"reflect"
	"testing"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/internal/gotypeutil"
	"github.com/fishtre-compagnie/husonym/internal/transformers/catalog"
)

// Every transformer of the catalogue has a capability: one added without fails here, and is
// never suggested until it has one.
func TestCapabilities_EveryTransformerOfTheCatalogue(t *testing.T) {
	for _, transformer := range catalog.Transformers(true) {
		if _, ok := Of(transformer.GetSource()); !ok {
			t.Errorf("%s has no capability", transformer.GetName())
		}
	}
	for source := range capabilities {
		if _, ok := catalog.BySource(true)[source]; !ok {
			t.Errorf("%v has a capability and is not in the catalogue", source)
		}
	}
}

// The table says what a transformer does under the catalogue's config: reading that config
// gives the table back.
func TestForConfig_TheCatalogueConfigIsTheTable(t *testing.T) {
	for _, transformer := range catalog.Transformers(true) {
		want, _ := Of(transformer.GetSource())
		got, ok := ForConfig(transformer.GetSource(), transformer.GetConfig())
		if !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: ForConfig = %+v, table = %+v", transformer.GetName(), got, want)
		}
	}
}

func TestForConfig_TheOptionsDecide(t *testing.T) {
	phone, _ := ForConfig(
		mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_PHONE_NUMBER,
		&mgmtv1alpha1.TransformerConfig{Config: &mgmtv1alpha1.TransformerConfig_TransformPhoneNumberConfig{
			TransformPhoneNumberConfig: &mgmtv1alpha1.TransformPhoneNumber{PreserveFormat: gotypeutil.ToPtr(false)},
		}},
	)
	if phone.KeepsFormat || phone.Unique || phone.Deterministic || !phone.Seedable {
		t.Errorf("a phone number transformed without its format: %+v", phone)
	}

	name, _ := ForConfig(
		mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_FIRST_NAME,
		&mgmtv1alpha1.TransformerConfig{Config: &mgmtv1alpha1.TransformerConfig_TransformFirstNameConfig{
			TransformFirstNameConfig: &mgmtv1alpha1.TransformFirstName{PreserveLength: gotypeutil.ToPtr(true)},
		}},
	)
	if !name.KeepsLength || name.KeepsFormat {
		t.Errorf("a first name transformed to its length: %+v", name)
	}

	card, _ := ForConfig(
		mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_CARD_NUMBER,
		&mgmtv1alpha1.TransformerConfig{Config: &mgmtv1alpha1.TransformerConfig_GenerateCardNumberConfig{
			GenerateCardNumberConfig: &mgmtv1alpha1.GenerateCardNumber{ValidLuhn: gotypeutil.ToPtr(false)},
		}},
	)
	if card.ValidCheckDigit {
		t.Errorf("a card number generated without Luhn: %+v", card)
	}

	email, _ := ForConfig(
		mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_EMAIL,
		&mgmtv1alpha1.TransformerConfig{Config: &mgmtv1alpha1.TransformerConfig_GenerateEmailConfig{
			GenerateEmailConfig: &mgmtv1alpha1.GenerateEmail{
				EmailType: mgmtv1alpha1.GenerateEmailType_GENERATE_EMAIL_TYPE_FULLNAME.Enum(),
			},
		}},
	)
	if email.Unique {
		t.Errorf("an email made of a name repeats: %+v", email)
	}

	uuid, _ := ForConfig(
		mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_UUID,
		&mgmtv1alpha1.TransformerConfig{Config: &mgmtv1alpha1.TransformerConfig_GenerateUuidConfig{
			GenerateUuidConfig: &mgmtv1alpha1.GenerateUuid{IncludeHyphens: gotypeutil.ToPtr(false)},
		}},
	)
	if uuid.FixedLength != 32 {
		t.Errorf("a UUID without hyphens is %d characters", uuid.FixedLength)
	}
}

func TestHasCheckDigit(t *testing.T) {
	for category, want := range map[string]bool{
		"credit_card": true, "iban": true, "nir": true, "siret": true, "email": false, "": false,
	} {
		if got := HasCheckDigit(category); got != want {
			t.Errorf("HasCheckDigit(%q) = %v", category, got)
		}
	}
}

func TestToDto(t *testing.T) {
	phone, _ := Of(mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_PHONE_NUMBER)
	dto := phone.ToDto()
	if !reflect.DeepEqual(dto.GetCategories(), []string{"phone_number"}) || dto.GetLocale() != "" {
		t.Errorf("phone: %v", dto)
	}
	want := []mgmtv1alpha1.TransformerGuarantee{
		mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_KEEPS_FORMAT,
		mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_KEEPS_LENGTH,
		mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_UNIQUE,
		mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_DETERMINISTIC,
	}
	if !reflect.DeepEqual(dto.GetGuarantees(), want) {
		t.Errorf("phone guarantees: %v", dto.GetGuarantees())
	}

	firstName, _ := Of(mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_FIRST_NAME)
	if got := firstName.ToDto(); got.GetLocale() != "en-US" || len(got.GetGuarantees()) != 0 {
		t.Errorf("first name: %v", got)
	}

	card := Capability{ValidCheckDigit: true}
	if got := card.Guarantees(); !reflect.DeepEqual(got, []mgmtv1alpha1.TransformerGuarantee{
		mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_VALID_CHECK_DIGIT,
	}) {
		t.Errorf("card: %v", got)
	}
}

// The system transformers come back with their capabilities, and the catalogue, which every
// request shares, is left as it is.
func TestWithCapabilities(t *testing.T) {
	transformers := catalog.Transformers(true)
	out := WithCapabilities(transformers)
	if len(out) != len(transformers) {
		t.Fatalf("got %d transformers, want %d", len(out), len(transformers))
	}
	for i, transformer := range out {
		if transformer.GetCapabilities() == nil {
			t.Errorf("%s has no capabilities", transformer.GetName())
		}
		if transformers[i].GetCapabilities() != nil {
			t.Errorf("%s: the catalogue was modified", transformers[i].GetName())
		}
	}
	email := SystemWithCapabilities(catalog.BySource(false)[mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_EMAIL])
	if !reflect.DeepEqual(email.GetCapabilities().GetCategories(), []string{"email"}) {
		t.Errorf("email: %v", email.GetCapabilities())
	}
}

// A user-defined transformer has the capabilities the ranking sees: what it declares in place
// of the categories and the locale of its system transformer, its guarantees on top.
func TestUserDefinedCapabilities(t *testing.T) {
	locale := "fr"
	udt := &mgmtv1alpha1.UserDefinedTransformer{
		Id:     "8a3c5f4e-0000-4000-8000-000000000001",
		Source: mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_JAVASCRIPT,
		Config: &mgmtv1alpha1.TransformerConfig{Config: &mgmtv1alpha1.TransformerConfig_TransformJavascriptConfig{
			TransformJavascriptConfig: &mgmtv1alpha1.TransformJavascript{Code: "return value;"},
		}},
	}
	// Declaring nothing, a JavaScript transformer is generic.
	got := UserDefinedCapabilities(udt)
	if got == nil || len(got.GetCategories()) != 0 || len(got.GetGuarantees()) != 0 {
		t.Errorf("javascript: %v", got)
	}

	udt.SuggestFor = &mgmtv1alpha1.TransformerSuggestFor{
		Categories: []string{"iban"},
		Locale:     &locale,
		Guarantees: []mgmtv1alpha1.TransformerGuarantee{
			mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_VALID_CHECK_DIGIT,
			mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_KEEPS_FORMAT,
		},
	}
	got = UserDefinedCapabilities(udt)
	if !reflect.DeepEqual(got.GetCategories(), []string{"iban"}) || got.GetLocale() != "fr" {
		t.Errorf("declared: %v", got)
	}
	// Keeping the format keeps the length too.
	want := []mgmtv1alpha1.TransformerGuarantee{
		mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_KEEPS_FORMAT,
		mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_KEEPS_LENGTH,
		mgmtv1alpha1.TransformerGuarantee_TRANSFORMER_GUARANTEE_VALID_CHECK_DIGIT,
	}
	if !reflect.DeepEqual(got.GetGuarantees(), want) {
		t.Errorf("declared guarantees: %v", got.GetGuarantees())
	}

	// A transformer the suggestions do not know has none.
	udt.Source = mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_UNSPECIFIED
	if got := UserDefinedCapabilities(udt); got != nil {
		t.Errorf("unknown source: %v", got)
	}
}
