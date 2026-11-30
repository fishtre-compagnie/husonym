package v1alpha1_connectiondataservice

import (
	"errors"
	"testing"

	"connectrpc.com/connect"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	"github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1/mgmtv1alpha1connect"
	"github.com/fishtre-compagnie/husonym/internal/connectiondata"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func mysqlConnection(database string) *mgmtv1alpha1.Connection {
	return &mgmtv1alpha1.Connection{Id: "c1", ConnectionConfig: &mgmtv1alpha1.ConnectionConfig{
		Config: &mgmtv1alpha1.ConnectionConfig_MysqlConfig{MysqlConfig: &mgmtv1alpha1.MysqlConnectionConfig{
			ConnectionConfig: &mgmtv1alpha1.MysqlConnectionConfig_Connection{
				Connection: &mgmtv1alpha1.MysqlConnection{Name: database},
			},
		}},
	}}
}

// The table is read alone — its columns, enriched, and its constraints — never the schema of
// the whole connection.
func Test_ReadTable_ReadsTheTableAlone(t *testing.T) {
	connections := mgmtv1alpha1connect.NewMockConnectionServiceClient(t)
	connections.EXPECT().GetConnection(mock.Anything, mock.Anything).Return(
		connect.NewResponse(&mgmtv1alpha1.GetConnectionResponse{Connection: mysqlConnection("shop")}), nil,
	)
	dataconn := connectiondata.NewMockConnectionDataService(t)
	dataconn.EXPECT().GetTableSchema(mock.Anything, "shop", "users").Return([]*mgmtv1alpha1.DatabaseColumn{
		{Schema: "shop", Table: "users", Column: "email", DataType: "varchar"},
	}, nil)
	constraints := &mgmtv1alpha1.GetConnectionTableConstraintsResponse{
		PrimaryKeyConstraints: map[string]*mgmtv1alpha1.PrimaryConstraint{"shop.users": {Columns: []string{"id"}}},
	}
	dataconn.EXPECT().GetTableConstraintsOfTable(mock.Anything, "shop", "users").Return(constraints, nil)
	builder := connectiondata.NewMockConnectionDataBuilder(t)
	builder.EXPECT().NewDataConnection(mock.Anything, mock.Anything).Return(dataconn, nil)

	s := &Service{cfg: &Config{}, connectionService: connections, connectiondatabuilder: builder}
	columns, got, err := s.ReadTable(t.Context(), "c1", "shop", "users")
	require.NoError(t, err)
	require.Len(t, columns, 1)
	require.Equal(t, "email", columns[0].GetDataCategory(), "the columns are enriched as GetConnectionSchema enriches them")
	require.Equal(t, constraints, got)
	dataconn.AssertNotCalled(t, "GetSchema", mock.Anything, mock.Anything)
	dataconn.AssertNotCalled(t, "GetTableConstraints", mock.Anything)
}

// A MySQL connection that names a database offers no table of another, as its schema does not.
func Test_ReadTable_OutsideTheDatabaseOfTheConnection(t *testing.T) {
	connections := mgmtv1alpha1connect.NewMockConnectionServiceClient(t)
	connections.EXPECT().GetConnection(mock.Anything, mock.Anything).Return(
		connect.NewResponse(&mgmtv1alpha1.GetConnectionResponse{Connection: mysqlConnection("shop")}), nil,
	)
	builder := connectiondata.NewMockConnectionDataBuilder(t)

	s := &Service{cfg: &Config{}, connectionService: connections, connectiondatabuilder: builder}
	columns, _, err := s.ReadTable(t.Context(), "c1", "billing", "users")
	require.NoError(t, err)
	require.Empty(t, columns)
}

var errNotYours = errors.New("test: not your connection")

// The connection is read with the caller's rights: refused, nothing is read.
func Test_ReadTable_RefusedConnection(t *testing.T) {
	connections := mgmtv1alpha1connect.NewMockConnectionServiceClient(t)
	connections.EXPECT().GetConnection(mock.Anything, mock.Anything).Return(nil, errNotYours)
	builder := connectiondata.NewMockConnectionDataBuilder(t)

	s := &Service{cfg: &Config{}, connectionService: connections, connectiondatabuilder: builder}
	_, _, err := s.ReadTable(t.Context(), "c1", "shop", "users")
	require.ErrorIs(t, err, errNotYours)
}
