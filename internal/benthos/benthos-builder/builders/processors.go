package benthosbuilder_builders

import (
	"context"
	"crypto/sha1" //nolint:gosec
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	te "github.com/fishtre-compagnie/husonym/worker/pkg/benthos/transformer_executor"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	sqlmanager_shared "github.com/fishtre-compagnie/husonym/backend/pkg/sqlmanager/shared"
	bb_internal "github.com/fishtre-compagnie/husonym/internal/benthos/benthos-builder/internal"
	javascript_userland "github.com/fishtre-compagnie/husonym/internal/javascript/userland"
	"github.com/fishtre-compagnie/husonym/internal/runconfigs"
	husonym_benthos "github.com/fishtre-compagnie/husonym/worker/pkg/benthos"
	"github.com/fishtre-compagnie/husonym/worker/pkg/benthos/transformers"
	transformer_utils "github.com/fishtre-compagnie/husonym/worker/pkg/benthos/transformers/utils"
	"github.com/fishtre-compagnie/husonym/worker/pkg/workflows/datasync/activities/shared"
	tablesync_shared "github.com/fishtre-compagnie/husonym/worker/pkg/workflows/tablesync/shared"
	"google.golang.org/protobuf/encoding/protojson"
)

func buildProcessorConfigsByRunType(
	ctx context.Context,
	userDefinedTransformers te.UserDefinedTransformerResolver,
	config *runconfigs.RunConfig,
	columnForeignKeysMap map[string][]*bb_internal.ReferenceKey,
	transformedFktoPkMap map[string][]*bb_internal.ReferenceKey,
	jobId, runId string,
	mappings []*mgmtv1alpha1.JobMapping,
	columnInfoMap map[string]*sqlmanager_shared.DatabaseSchemaRow,
	jobSourceOptions *mgmtv1alpha1.JobSourceOptions,
	mappedKeys []string,
) ([]*husonym_benthos.ProcessorConfig, error) {
	if config.RunType() == runconfigs.RunTypeUpdate {
		// sql update processor configs
		processorConfigs := buildSqlUpdateProcessorConfigs(
			config,
			jobId,
			runId,
			transformedFktoPkMap,
		)
		return processorConfigs, nil
	} else {
		// sql insert processor configs
		fkSourceCols := []string{}
		for col := range columnForeignKeysMap {
			fkSourceCols = append(fkSourceCols, col)
		}
		processorConfigs, err := buildProcessorConfigs(
			ctx,
			userDefinedTransformers,
			mappings,
			columnInfoMap,
			transformedFktoPkMap,
			fkSourceCols,
			jobId,
			runId,
			config,
			jobSourceOptions,
			mappedKeys,
		)
		if err != nil {
			return nil, err
		}
		return processorConfigs, nil
	}
}

func buildSqlUpdateProcessorConfigs(
	config *runconfigs.RunConfig,
	jobId, runId string,
	transformedFktoPkMap map[string][]*bb_internal.ReferenceKey,
) []*husonym_benthos.ProcessorConfig {
	processorConfigs := []*husonym_benthos.ProcessorConfig{}
	for fkCol, pks := range transformedFktoPkMap {
		for _, pk := range pks {
			if !slices.Contains(config.InsertColumns(), fkCol) {
				continue
			}

			// circular dependent foreign key
			hashedKey := husonym_benthos.HashBenthosCacheKey(jobId, runId, pk.Table, pk.Column)
			requestMap := fmt.Sprintf(
				`root = if this.%q == null { deleted() } else { this }`,
				fkCol,
			)
			argsMapping := fmt.Sprintf(`root = [%q, json(%q)]`, hashedKey, fkCol)
			resultMap := fmt.Sprintf("root.%q = this", fkCol)
			fkBranch := buildRedisGetBranchConfig(
				resultMap,
				argsMapping,
				&requestMap,
			)
			processorConfigs = append(
				processorConfigs,
				&husonym_benthos.ProcessorConfig{Branch: fkBranch},
			)
		}
	}

	if len(processorConfigs) > 0 {
		for _, pk := range config.PrimaryKeys() {
			// primary key
			hashedKey := husonym_benthos.HashBenthosCacheKey(jobId, runId, config.Table(), pk)
			pkRequestMap := fmt.Sprintf(`root = if this.%q == null { deleted() } else { this }`, pk)
			pkArgsMapping := fmt.Sprintf(`root = [%q, json(%q)]`, hashedKey, pk)
			pkResultMap := fmt.Sprintf("root.%q = this", pk)
			pkBranch := buildRedisGetBranchConfig(
				pkResultMap,
				pkArgsMapping,
				&pkRequestMap,
			)
			processorConfigs = append(
				processorConfigs,
				&husonym_benthos.ProcessorConfig{Branch: pkBranch},
			)
		}
		// add catch and error processor
		processorConfigs = append(
			processorConfigs,
			&husonym_benthos.ProcessorConfig{Catch: []*husonym_benthos.ProcessorConfig{
				{Error: &husonym_benthos.ErrorProcessorConfig{
					ErrorMsg: `${! error()}`,
				}},
			}},
		)
	}
	return processorConfigs
}

func buildProcessorConfigs(
	ctx context.Context,
	userDefinedTransformers te.UserDefinedTransformerResolver,
	cols []*mgmtv1alpha1.JobMapping,
	tableColumnInfo map[string]*sqlmanager_shared.DatabaseSchemaRow,
	transformedFktoPkMap map[string][]*bb_internal.ReferenceKey,
	fkSourceCols []string,
	jobId, runId string,
	runconfig *runconfigs.RunConfig,
	jobSourceOptions *mgmtv1alpha1.JobSourceOptions,
	mappedKeys []string,
) ([]*husonym_benthos.ProcessorConfig, error) {
	// filter columns by config insert cols
	filteredCols := []*mgmtv1alpha1.JobMapping{}
	for _, col := range cols {
		if slices.Contains(runconfig.InsertColumns(), col.Column) {
			filteredCols = append(filteredCols, col)
		}
	}
	jsCode, err := extractJsFunctionsAndOutputs(ctx, userDefinedTransformers, filteredCols)
	if err != nil {
		return nil, err
	}

	mutations, err := buildMutationConfigs(
		ctx,
		userDefinedTransformers,
		filteredCols,
		tableColumnInfo,
		runconfig.SplitColumnPaths(),
	)
	if err != nil {
		return nil, err
	}

	cacheBranches := buildBranchCacheConfigs(
		filteredCols,
		transformedFktoPkMap,
		jobId,
		runId,
	)

	pkMapping := buildPrimaryKeyMappingConfigs(filteredCols, fkSourceCols)

	defaultTransformerConfig, err := buildDefaultTransformerConfigs(jobSourceOptions, mappedKeys)
	if err != nil {
		return nil, err
	}
	var processorConfigs []*husonym_benthos.ProcessorConfig
	if pkMapping != "" {
		processorConfigs = append(
			processorConfigs,
			&husonym_benthos.ProcessorConfig{Mapping: &pkMapping},
		)
	}
	if mutations != "" {
		processorConfigs = append(
			processorConfigs,
			&husonym_benthos.ProcessorConfig{Mutation: &mutations},
		)
	}
	if jsCode != "" {
		processorConfigs = append(
			processorConfigs,
			&husonym_benthos.ProcessorConfig{
				HusonymJavascript: &husonym_benthos.HusonymJavascriptConfig{Code: jsCode},
			},
		)
	}
	if len(cacheBranches) > 0 {
		for _, config := range cacheBranches {
			processorConfigs = append(
				processorConfigs,
				&husonym_benthos.ProcessorConfig{Branch: config},
			)
		}
	}
	if defaultTransformerConfig != nil {
		processorConfigs = append(
			processorConfigs,
			&husonym_benthos.ProcessorConfig{HusonymDefaultTransformer: defaultTransformerConfig},
		)
	}

	if len(processorConfigs) > 0 {
		// add catch and error processor
		processorConfigs = append(
			processorConfigs,
			&husonym_benthos.ProcessorConfig{Catch: []*husonym_benthos.ProcessorConfig{
				{Error: &husonym_benthos.ErrorProcessorConfig{
					ErrorMsg: `${! error()}`,
				}},
			}},
		)
	}

	return processorConfigs, err
}

func buildDefaultTransformerConfigs(
	jobSourceOptions *mgmtv1alpha1.JobSourceOptions,
	mappedKeys []string,
) (*husonym_benthos.HusonymDefaultTransformerConfig, error) {
	// only available for dynamodb source
	if jobSourceOptions == nil || jobSourceOptions.GetDynamodb() == nil {
		return nil, nil
	}

	sourceOptBits, err := protojson.Marshal(jobSourceOptions)
	if err != nil {
		return nil, err
	}
	return &husonym_benthos.HusonymDefaultTransformerConfig{
		JobSourceOptionsString: string(sourceOptBits),
		MappedKeys:             mappedKeys,
	}, nil
}

func extractJsFunctionsAndOutputs(
	ctx context.Context,
	userDefinedTransformers te.UserDefinedTransformerResolver,
	cols []*mgmtv1alpha1.JobMapping,
) (string, error) {
	var benthosOutputs []string
	var jsFunctions []string

	for _, col := range cols {
		jmTransformer := col.GetTransformer()
		if shouldProcessStrict(jmTransformer) {
			if jmTransformer.GetConfig().GetUserDefinedTransformerConfig() != nil {
				val, err := convertUserDefinedFunctionConfig(
					ctx,
					userDefinedTransformers,
					col.GetTransformer(),
				)
				if err != nil {
					return "", fmt.Errorf("unable to look up user defined transformer config by id: %w", err)
				}
				jmTransformer = val
			}
			switch cfg := jmTransformer.GetConfig().GetConfig().(type) {
			case *mgmtv1alpha1.TransformerConfig_TransformJavascriptConfig:
				code := cfg.TransformJavascriptConfig.GetCode()
				if code != "" {
					jsFunctions = append(
						jsFunctions,
						constructJsFunction(code, col.Column, mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_JAVASCRIPT),
					)
					benthosOutputs = append(
						benthosOutputs,
						constructBenthosJavascriptObject(
							col.Column,
							mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_JAVASCRIPT,
						),
					)
				}
			case *mgmtv1alpha1.TransformerConfig_GenerateJavascriptConfig:
				code := cfg.GenerateJavascriptConfig.GetCode()
				if code != "" {
					jsFunctions = append(
						jsFunctions,
						constructJsFunction(code, col.Column, mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_JAVASCRIPT),
					)
					benthosOutputs = append(
						benthosOutputs,
						constructBenthosJavascriptObject(col.Column, mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_JAVASCRIPT),
					)
				}
			}
		}
	}

	if len(jsFunctions) > 0 {
		return javascript_userland.GetFunction(jsFunctions, benthosOutputs), nil
	} else {
		return "", nil
	}
}

// Checks if it is a gen or transform javascript
func isJavascriptTransformer(jmt *mgmtv1alpha1.JobMappingTransformer) bool {
	if jmt == nil {
		return false
	}

	isConfig := jmt.GetConfig().GetTransformJavascriptConfig() != nil ||
		jmt.GetConfig().GetGenerateJavascriptConfig() != nil
	return isConfig
}

func buildIdentityCursors(
	ctx context.Context,
	userDefinedTransformers te.UserDefinedTransformerResolver,
	cols []*mgmtv1alpha1.JobMapping,
) (map[string]*tablesync_shared.IdentityCursor, error) {
	cursors := map[string]*tablesync_shared.IdentityCursor{}

	for _, col := range cols {
		transformer := col.GetTransformer()

		if transformer.GetConfig().GetUserDefinedTransformerConfig() != nil {
			val, err := convertUserDefinedFunctionConfig(ctx, userDefinedTransformers, transformer)
			if err != nil {
				return nil, fmt.Errorf(
					"unable to look up user defined transformer config by id: %w",
					err,
				)
			}
			transformer = val
		}

		scrambleConfig := transformer.GetConfig().GetTransformScrambleIdentityConfig()
		if scrambleConfig != nil {
			cursors[buildScrambleIdentityToken(col)] = tablesync_shared.NewDefaultIdentityCursor()
		}
	}

	return cursors, nil
}

func buildMutationConfigs(
	ctx context.Context,
	userDefinedTransformers te.UserDefinedTransformerResolver,
	cols []*mgmtv1alpha1.JobMapping,
	tableColumnInfo map[string]*sqlmanager_shared.DatabaseSchemaRow,
	splitColumnPaths bool,
) (string, error) {
	mutations := []string{}

	for _, col := range cols {
		colInfo := tableColumnInfo[col.GetColumn()]
		if shouldProcessColumn(col.GetTransformer()) {
			if col.GetTransformer().GetConfig().GetUserDefinedTransformerConfig() != nil {
				// handle user defined transformer -> get the user defined transformer configs using the id
				val, err := convertUserDefinedFunctionConfig(
					ctx,
					userDefinedTransformers,
					col.GetTransformer(),
				)
				if err != nil {
					return "", fmt.Errorf("unable to look up user defined transformer config by id: %w", err)
				}
				col.Transformer = val
			}
			if !isJavascriptTransformer(col.GetTransformer()) {
				mutation, err := computeMutationFunction(col, colInfo, splitColumnPaths)
				if err != nil {
					return "", fmt.Errorf(
						"%s is not a supported transformer: %w",
						col.GetTransformer(),
						err,
					)
				}
				mutations = append(
					mutations,
					fmt.Sprintf(
						"root.%s = %s",
						getBenthosColumnKey(col.GetColumn(), splitColumnPaths),
						mutation,
					),
				)
			}
		}
	}
	return strings.Join(mutations, "\n"), nil
}

const pathSeparator = "."

func getBenthosColumnKey(column string, shouldSplitPath bool) string {
	if shouldSplitPath {
		segments := strings.Split(column, pathSeparator)
		quotedSegments := make([]string, 0, len(segments))
		for _, segment := range segments {
			quotedSegments = append(quotedSegments, fmt.Sprintf("%q", segment))
		}
		return strings.Join(quotedSegments, pathSeparator)
	}
	return fmt.Sprintf("%q", column)
}

func buildPrimaryKeyMappingConfigs(cols []*mgmtv1alpha1.JobMapping, primaryKeys []string) string {
	mappings := []string{}
	for _, col := range cols {
		if shouldProcessColumn(col.Transformer) && slices.Contains(primaryKeys, col.Column) {
			mappings = append(
				mappings,
				fmt.Sprintf(
					"meta %s = this.%q",
					hashPrimaryKeyMetaKey(col.Schema, col.Table, col.Column),
					col.Column,
				),
			)
		}
	}
	return strings.Join(mappings, "\n")
}

func hashPrimaryKeyMetaKey(schema, table, column string) string {
	return generateSha1Hash(fmt.Sprintf("husonym_%s_%s_%s", schema, table, column))
}

func generateSha1Hash(input string) string {
	hasher := sha1.New() //nolint:gosec
	hasher.Write([]byte(input))
	hashBytes := hasher.Sum(nil)
	return hex.EncodeToString(hashBytes)
}

func buildBranchCacheConfigs(
	cols []*mgmtv1alpha1.JobMapping,
	transformedFktoPkMap map[string][]*bb_internal.ReferenceKey,
	jobId, runId string,
) []*husonym_benthos.BranchConfig {
	branchConfigs := []*husonym_benthos.BranchConfig{}
	for _, col := range cols {
		fks, ok := transformedFktoPkMap[col.Column]
		if ok {
			for _, fk := range fks {
				// skip self referencing cols
				if fk.Table == husonym_benthos.BuildBenthosTable(col.Schema, col.Table) {
					continue
				}

				hashedKey := husonym_benthos.HashBenthosCacheKey(jobId, runId, fk.Table, fk.Column)
				requestMap := fmt.Sprintf(
					`root = if this.%q == null { deleted() } else { this }`,
					col.Column,
				)
				argsMapping := fmt.Sprintf(`root = [%q, json(%q)]`, hashedKey, col.Column)
				resultMap := fmt.Sprintf("root.%q = this", col.Column)
				br := buildRedisGetBranchConfig(
					resultMap,
					argsMapping,
					&requestMap,
				)
				branchConfigs = append(branchConfigs, br)
			}
		}
	}
	return branchConfigs
}

func buildRedisGetBranchConfig(
	resultMap, argsMapping string,
	requestMap *string,
) *husonym_benthos.BranchConfig {
	return &husonym_benthos.BranchConfig{
		RequestMap: requestMap,
		Processors: []husonym_benthos.ProcessorConfig{
			{
				Redis: &husonym_benthos.RedisProcessorConfig{
					Command:     "hget",
					ArgsMapping: argsMapping,
				},
			},
		},
		ResultMap: &resultMap,
	}
}

func constructJsFunction(jsCode, col string, source mgmtv1alpha1.TransformerSource) string {
	switch source {
	case mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_JAVASCRIPT:
		return javascript_userland.GetTransformJavascriptFunction(jsCode, col, true)
	case mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_JAVASCRIPT:
		return javascript_userland.GetGenerateJavascriptFunction(jsCode, col)
	default:
		return ""
	}
}

func constructBenthosJavascriptObject(col string, source mgmtv1alpha1.TransformerSource) string {
	switch source {
	case mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_TRANSFORM_JAVASCRIPT:
		return javascript_userland.BuildOutputSetter(col, true, true)
	case mgmtv1alpha1.TransformerSource_TRANSFORMER_SOURCE_GENERATE_JAVASCRIPT:
		return javascript_userland.BuildOutputSetter(col, false, false)
	default:
		return ""
	}
}

// takes in an user defined config with just an id field and return the right transformer config for that user defined function id
func convertUserDefinedFunctionConfig(
	ctx context.Context,
	userDefinedTransformers te.UserDefinedTransformerResolver,
	t *mgmtv1alpha1.JobMappingTransformer,
) (*mgmtv1alpha1.JobMappingTransformer, error) {
	config, err := userDefinedTransformers.GetUserDefinedTransformer(ctx, t.GetConfig().GetUserDefinedTransformerConfig().GetId())
	if err != nil {
		return nil, err
	}
	return &mgmtv1alpha1.JobMappingTransformer{Config: config}, nil
}

func computeMutationFunction(
	col *mgmtv1alpha1.JobMapping,
	colInfo *sqlmanager_shared.DatabaseSchemaRow,
	splitColumnPath bool,
) (string, error) {
	var maxLen int64 = 10000
	if colInfo != nil && colInfo.CharacterMaximumLength > 0 {
		maxLen = int64(colInfo.CharacterMaximumLength)
	}

	formattedColPath := getBenthosColumnKey(col.Column, splitColumnPath)
	config := col.GetTransformer().GetConfig()

	switch cfg := config.GetConfig().(type) {
	case *mgmtv1alpha1.TransformerConfig_GenerateCategoricalConfig:
		opts, err := transformers.NewGenerateCategoricalOptsFromConfig(cfg.GenerateCategoricalConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateEmailConfig:
		opts, err := transformers.NewGenerateEmailOptsFromConfig(cfg.GenerateEmailConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_TransformEmailConfig:
		opts, err := transformers.NewTransformEmailOptsFromConfig(cfg.TransformEmailConfig, &maxLen)
		if err != nil {
			return "", nil
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateBoolConfig:
		opts, err := transformers.NewGenerateBoolOptsFromConfig(cfg.GenerateBoolConfig)
		if err != nil {
			return "", nil
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateCardNumberConfig:
		opts, err := transformers.NewGenerateCardNumberOptsFromConfig(cfg.GenerateCardNumberConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateCityConfig:
		opts, err := transformers.NewGenerateCityOptsFromConfig(cfg.GenerateCityConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateE164PhoneNumberConfig:
		opts, err := transformers.NewGenerateInternationalPhoneNumberOptsFromConfig(cfg.GenerateE164PhoneNumberConfig)
		if err != nil {
			return "", nil
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateFirstNameConfig:
		opts, err := transformers.NewGenerateFirstNameOptsFromConfig(cfg.GenerateFirstNameConfig, &maxLen)
		if err != nil {
			return "", nil
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateFloat64Config:
		var precision *int64
		if cfg.GenerateFloat64Config.GetPrecision() > 0 {
			userDefinedPrecision := cfg.GenerateFloat64Config.GetPrecision()
			precision = &userDefinedPrecision
			cfg.GenerateFloat64Config.Precision = &userDefinedPrecision
		}
		if colInfo != nil && colInfo.NumericPrecision > 0 {
			newPrecision := transformer_utils.Ceil(*precision, int64(colInfo.NumericPrecision))
			precision = &newPrecision
		}
		if precision != nil {
			config.GetGenerateFloat64Config().Precision = precision
		}

		var scale *int64
		if colInfo != nil && colInfo.NumericScale >= 0 {
			newScale := int64(colInfo.NumericScale)
			scale = &newScale
		}

		opts, err := transformers.NewGenerateFloat64OptsFromConfig(cfg.GenerateFloat64Config, scale)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateFullAddressConfig:
		opts, err := transformers.NewGenerateFullAddressOptsFromConfig(cfg.GenerateFullAddressConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateFullNameConfig:
		opts, err := transformers.NewGenerateFullNameOptsFromConfig(cfg.GenerateFullNameConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateGenderConfig:
		opts, err := transformers.NewGenerateGenderOptsFromConfig(cfg.GenerateGenderConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateInt64PhoneNumberConfig:
		opts, err := transformers.NewGenerateInt64PhoneNumberOptsFromConfig(cfg.GenerateInt64PhoneNumberConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateInt64Config:
		opts, err := transformers.NewGenerateInt64OptsFromConfig(cfg.GenerateInt64Config)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateLastNameConfig:
		opts, err := transformers.NewGenerateLastNameOptsFromConfig(cfg.GenerateLastNameConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateSha256HashConfig:
		opts, err := transformers.NewGenerateSHA256HashOptsFromConfig(cfg.GenerateSha256HashConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateSsnConfig:
		opts, err := transformers.NewGenerateSSNOptsFromConfig(cfg.GenerateSsnConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateStateConfig:
		opts, err := transformers.NewGenerateStateOptsFromConfig(cfg.GenerateStateConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateStreetAddressConfig:
		opts, err := transformers.NewGenerateStreetAddressOptsFromConfig(cfg.GenerateStreetAddressConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateStringPhoneNumberConfig:
		opts, err := transformers.NewGenerateStringPhoneNumberOptsFromConfig(cfg.GenerateStringPhoneNumberConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateStringConfig:
		// todo: we need to pull in the min from the database schema
		opts, err := transformers.NewGenerateRandomStringOptsFromConfig(cfg.GenerateStringConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateUnixtimestampConfig:
		opts, err := transformers.NewGenerateUnixTimestampOptsFromConfig(cfg.GenerateUnixtimestampConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateUsernameConfig:
		opts, err := transformers.NewGenerateUsernameOptsFromConfig(cfg.GenerateUsernameConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateUtctimestampConfig:
		opts, err := transformers.NewGenerateUTCTimestampOptsFromConfig(cfg.GenerateUtctimestampConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateUuidConfig:
		opts, err := transformers.NewGenerateUUIDOptsFromConfig(cfg.GenerateUuidConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateZipcodeConfig:
		opts, err := transformers.NewGenerateZipcodeOptsFromConfig(cfg.GenerateZipcodeConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_TransformE164PhoneNumberConfig:
		opts, err := transformers.NewTransformE164PhoneNumberOptsFromConfig(cfg.TransformE164PhoneNumberConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_TransformFirstNameConfig:
		opts, err := transformers.NewTransformFirstNameOptsFromConfig(cfg.TransformFirstNameConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_TransformFloat64Config:
		var precision *int64
		if colInfo != nil && colInfo.NumericPrecision > 0 {
			newPrecision := int64(colInfo.NumericPrecision)
			precision = &newPrecision
		}
		var scale *int64
		if colInfo != nil && colInfo.NumericScale >= 0 {
			newScale := int64(colInfo.NumericScale)
			scale = &newScale
		}
		opts, err := transformers.NewTransformFloat64OptsFromConfig(cfg.TransformFloat64Config, scale, precision)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_TransformFullNameConfig:
		opts, err := transformers.NewTransformFullNameOptsFromConfig(cfg.TransformFullNameConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_TransformInt64PhoneNumberConfig:
		opts, err := transformers.NewTransformInt64PhoneNumberOptsFromConfig(cfg.TransformInt64PhoneNumberConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_TransformInt64Config:
		opts, err := transformers.NewTransformInt64OptsFromConfig(cfg.TransformInt64Config)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_TransformLastNameConfig:
		opts, err := transformers.NewTransformLastNameOptsFromConfig(cfg.TransformLastNameConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_TransformPhoneNumberConfig:
		if cfg.TransformPhoneNumberConfig.GetPreserveFormat() {
			return transformers.BuildPhoneNumberPreserveFormatBloblang(formattedColPath), nil
		}
		opts, err := transformers.NewTransformStringPhoneNumberOptsFromConfig(cfg.TransformPhoneNumberConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_TransformStringConfig:
		minLength := int64(3) // todo: we need to pull in this value from the database schema
		opts, err := transformers.NewTransformStringOptsFromConfig(cfg.TransformStringConfig, &minLength, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_Nullconfig:
		return shared.NullString, nil
	case *mgmtv1alpha1.TransformerConfig_GenerateDefaultConfig:
		return `"DEFAULT"`, nil
	case *mgmtv1alpha1.TransformerConfig_TransformCharacterScrambleConfig:
		opts, err := transformers.NewTransformCharacterScrambleOptsFromConfig(cfg.TransformCharacterScrambleConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateCountryConfig:
		opts, err := transformers.NewGenerateCountryOptsFromConfig(cfg.GenerateCountryConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateBusinessNameConfig:
		opts, err := transformers.NewGenerateBusinessNameOptsFromConfig(cfg.GenerateBusinessNameConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_GenerateIpAddressConfig:
		opts, err := transformers.NewGenerateIpAddressOptsFromConfig(cfg.GenerateIpAddressConfig, &maxLen)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(), nil
	case *mgmtv1alpha1.TransformerConfig_TransformUuidConfig:
		opts, err := transformers.NewTransformUuidOptsFromConfig(cfg.TransformUuidConfig)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_TransformScrambleIdentityConfig:
		token := buildScrambleIdentityToken(col)
		opts, err := transformers.NewTransformIdentityScrambleOptsFromConfigWithToken(token)
		if err != nil {
			return "", err
		}
		return opts.BuildBloblangString(formattedColPath), nil
	case *mgmtv1alpha1.TransformerConfig_TransformPiiTextConfig:
		opts, err := transformers.NewTransformPiiTextOptsFromConfig(cfg.TransformPiiTextConfig)
		if err != nil {
			return "", err
		}
		bloblangString, err := opts.BuildBloblangString(formattedColPath)
		if err != nil {
			return "", fmt.Errorf("unable to build bloblang string for TransformPiiText: %w", err)
		}
		return bloblangString, nil
	case *mgmtv1alpha1.TransformerConfig_ComposeColumnsConfig:
		// Only Athanor composes a column from others: the config of every job is built for
		// Benthos too, the table plan Athanor runs is drawn from it, so it must build. A run on
		// Benthos is refused at its start (shared.BenthosRuns); this is never reached by a row.
		return `throw("the transformer composing a column from others runs only with athanor")`, nil
	default:
		return "", fmt.Errorf("unsupported transformer: %T", cfg)
	}
}

func buildScrambleIdentityToken(col *mgmtv1alpha1.JobMapping) string {
	return husonym_benthos.ToSha256(
		fmt.Sprintf("%s.%s.%s", col.GetSchema(), col.GetTable(), col.GetColumn()),
	)
}

func shouldProcessColumn(t *mgmtv1alpha1.JobMappingTransformer) bool {
	switch t.GetConfig().GetConfig().(type) {
	case *mgmtv1alpha1.TransformerConfig_PassthroughConfig,
		nil:
		return false
	default:
		return true
	}
}

func shouldProcessStrict(t *mgmtv1alpha1.JobMappingTransformer) bool {
	switch t.GetConfig().GetConfig().(type) {
	case *mgmtv1alpha1.TransformerConfig_PassthroughConfig,
		*mgmtv1alpha1.TransformerConfig_GenerateDefaultConfig,
		*mgmtv1alpha1.TransformerConfig_Nullconfig,
		nil:
		return false
	default:
		return true
	}
}
