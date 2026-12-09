package setup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type SQLAllocationStore struct { DB *sql.DB }

func (s SQLAllocationStore) CreatePending(ctx context.Context, a Allocation) error {
	if s.DB == nil { return errors.New("control-plane database is not configured") }
	if a.UserID == "" || a.DatabaseName == "" || a.MusicRoot == "" || a.DataRoot == "" {
		return errors.New("tenant allocation is incomplete")
	}
	_,err:=s.DB.ExecContext(ctx,`
		INSERT INTO tenant_allocations
			(user_id,database_name,music_root,data_root,provisioning_state)
		VALUES (?,?,?,?, 'admin_created')
		ON DUPLICATE KEY UPDATE
			music_root=VALUES(music_root),
			data_root=VALUES(data_root)
	`,a.UserID,a.DatabaseName,a.MusicRoot,a.DataRoot)
	if err!=nil{return fmt.Errorf("save tenant allocation: %w",err)}
	return nil
}

func (s SQLAllocationStore) SetState(ctx context.Context,userID,state string)error{
	if s.DB==nil{return errors.New("control-plane database is not configured")}
	result,err:=s.DB.ExecContext(ctx,"UPDATE tenant_allocations SET provisioning_state=? WHERE user_id=?",state,userID)
	if err!=nil{return fmt.Errorf("update tenant provisioning state: %w",err)}
	rows,err:=result.RowsAffected();if err!=nil{return err}
	if rows==0 {
		var exists int
		if err:=s.DB.QueryRowContext(ctx,"SELECT COUNT(*) FROM tenant_allocations WHERE user_id=?",userID).Scan(&exists);err!=nil{return err}
		if exists==0{return errors.New("tenant allocation does not exist")}
	}
	return nil
}
