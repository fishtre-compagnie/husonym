package v1alpha1_connectiondataservice

import (
	"context"

	"connectrpc.com/connect"
	mgmtv1alpha1 "github.com/fishtre-compagnie/husonym/backend/gen/go/protos/mgmt/v1alpha1"
	logger_interceptor "github.com/fishtre-compagnie/husonym/backend/internal/connect/interceptors/logger"
	dbconnectconfig "github.com/fishtre-compagnie/husonym/backend/pkg/dbconnect-config"
	"github.com/fishtre-compagnie/husonym/backend/pkg/piidetect"
	"golang.org/x/sync/errgroup"
)

// ReadTable reads what the transformer suggestions of one table need: its columns, enriched
// by the PII detection as GetConnectionSchema enriches them, and its constraints, keyed as
// GetConnectionTableConstraints keys them. It reads no value of the table.
//
// The connection is read with the caller's rights, as GetConnectionSchema reads it, and a
// MySQL connection that names a database offers no table of another. Only the table is read:
// GetConnectionSchema and GetConnectionTableConstraints read every table of the connection,
// which took seconds on a database of hundreds of tables to answer for one column.
func (s *Service) ReadTable(
	ctx context.Context,
	connectionId, schema, table string,
) ([]*mgmtv1alpha1.DatabaseColumn, *mgmtv1alpha1.GetConnectionTableConstraintsResponse, error) {
	logger := logger_interceptor.GetLoggerFromContextOrDefault(ctx).With("connectionId", connectionId)
	connResp, err := s.connectionService.GetConnection(
		ctx,
		connect.NewRequest(&mgmtv1alpha1.GetConnectionRequest{Id: connectionId}),
	)
	if err != nil {
		return nil, nil, err
	}
	connection := connResp.Msg.GetConnection()
	if !dbconnectconfig.InMysqlDatabaseScope(dbconnectconfig.MysqlDatabaseScope(connection), schema) {
		return []*mgmtv1alpha1.DatabaseColumn{}, &mgmtv1alpha1.GetConnectionTableConstraintsResponse{}, nil
	}
	dataconn, err := s.connectiondatabuilder.NewDataConnection(logger, connection)
	if err != nil {
		return nil, nil, err
	}

	var columns []*mgmtv1alpha1.DatabaseColumn
	var constraints *mgmtv1alpha1.GetConnectionTableConstraintsResponse
	errgrp, errctx := errgroup.WithContext(ctx)
	errgrp.Go(func() error {
		read, err := dataconn.GetTableSchema(errctx, schema, table)
		columns = read
		return err
	})
	errgrp.Go(func() error {
		read, err := dataconn.GetTableConstraintsOfTable(errctx, schema, table)
		constraints = read
		return err
	})
	if err := errgrp.Wait(); err != nil {
		return nil, nil, err
	}
	piidetect.Enrich(columns)
	return columns, constraints, nil
}
