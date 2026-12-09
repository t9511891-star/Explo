ALTER TABLE tenant_allocations
    DROP CONSTRAINT chk_tenant_provisioning_state,
    ADD CONSTRAINT chk_tenant_provisioning_state CHECK (
        provisioning_state IN (
            'uninitialized', 'admin_created', 'folders_ready',
            'database_provisioning', 'database_ready', 'backup_verified',
            'ready', 'awaiting_music_root', 'failed_recoverable', 'disabled'
        )
    );
