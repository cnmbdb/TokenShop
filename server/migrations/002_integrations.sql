UPDATE roles SET permissions=array_append(permissions,'integrations.manage') WHERE id=2 AND builtin;
