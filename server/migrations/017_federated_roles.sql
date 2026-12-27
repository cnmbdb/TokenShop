-- Only New API login and directory synchronization establish upstream roles.
ALTER TABLE newapi_directory ADD COLUMN upstream_role integer NOT NULL DEFAULT 0;
INSERT INTO roles(name, permissions, builtin)
VALUES ('New API 管理员', '{verify.read,users.read,audit.read,pool.manage,suppliers.review,integrations.manage,mail.manage,extensions.manage}', true);
