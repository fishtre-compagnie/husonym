package connectiondata

import (
	"context"
	"errors"

	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
)

// The connections that are not SQL databases have no constraints to read, for one table as
// for all of them (see their GetTableConstraints).

func (s *AwsDynamodbConnectionDataService) GetTableConstraintsOfTable(
	context.Context, string, string,
) (*mgmtv1alpha1.GetConnectionTableConstraintsResponse, error) {
	return nil, errors.ErrUnsupported
}

func (s *MongoDbConnectionDataService) GetTableConstraintsOfTable(
	context.Context, string, string,
) (*mgmtv1alpha1.GetConnectionTableConstraintsResponse, error) {
	return nil, errors.ErrUnsupported
}

func (s *AwsS3ConnectionDataService) GetTableConstraintsOfTable(
	context.Context, string, string,
) (*mgmtv1alpha1.GetConnectionTableConstraintsResponse, error) {
	return nil, errors.ErrUnsupported
}

func (s *GcpConnectionDataService) GetTableConstraintsOfTable(
	context.Context, string, string,
) (*mgmtv1alpha1.GetConnectionTableConstraintsResponse, error) {
	return nil, errors.ErrUnsupported
}
