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
