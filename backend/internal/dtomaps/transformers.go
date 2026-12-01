package dtomaps

import (
	"fmt"

	db_queries "github.com/fishtre-compagnie/husonym/backend/gen/go/db"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/pkg/transformercaps"
	"github.com/fishtre-compagnie/husonym/internal/husonymdb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func ToUserDefinedTransformerDto(
	input *db_queries.HusonymApiTransformer,
	systemTransformers map[mgmtv1alpha1.TransformerSource]*mgmtv1alpha1.SystemTransformer,
) (*mgmtv1alpha1.UserDefinedTransformer, error) {
	if _, ok := mgmtv1alpha1.TransformerSource_name[input.Source]; !ok {
		return nil, fmt.Errorf("%d is not a valid transformer source", input.Source)
	}
	source := mgmtv1alpha1.TransformerSource(input.Source)
	transformer, ok := systemTransformers[source]
	if !ok {
		return nil, fmt.Errorf(
			"source %d is valid, but was not found in system transformers map",
			input.Source,
		)
	}
	dto, err := input.TransformerConfig.ToTransformerConfigDto()
	if err != nil {
		return nil, err
	}
	out := &mgmtv1alpha1.UserDefinedTransformer{
		Id:          husonymdb.UUIDString(input.ID),
		Name:        input.Name,
		Description: input.Description,
		Source:      source,
		DataTypes:   transformer.DataTypes,
		Config:      dto,
		CreatedAt:   timestamppb.New(input.CreatedAt.Time),
		UpdatedAt:   timestamppb.New(input.UpdatedAt.Time),
		AccountId:   husonymdb.UUIDString(input.AccountID),
		Labels:      append([]string{}, input.Labels...),
		SuggestFor:  toSuggestForDto(input),
	}
	out.Capabilities = transformercaps.UserDefinedCapabilities(out)
	return out, nil
}

// toSuggestForDto reads what a user-defined transformer declares it is made for; nil when it
// names no category, which is how a transformer that declares nothing is stored. A guarantee
// whose name this version does not know is left out.
func toSuggestForDto(input *db_queries.HusonymApiTransformer) *mgmtv1alpha1.TransformerSuggestFor {
	if len(input.SuggestCategories) == 0 {
		return nil
	}
	declared := &mgmtv1alpha1.TransformerSuggestFor{
		Categories: append([]string{}, input.SuggestCategories...),
	}
	if input.SuggestLocale.Valid {
		locale := input.SuggestLocale.String
		declared.Locale = &locale
	}
	for _, name := range input.SuggestGuarantees {
		if value, ok := mgmtv1alpha1.TransformerGuarantee_value[name]; ok && value != 0 {
			declared.Guarantees = append(declared.Guarantees, mgmtv1alpha1.TransformerGuarantee(value))
		}
	}
	return declared
}
