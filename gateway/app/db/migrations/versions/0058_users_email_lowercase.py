"""users.email is an identity: stored in lower case, unique without regard to case

The e-mail is how a person is named in the row rules of a semantic model and how the sign-in finds
an account, so «Anna@x.com» and «anna@x.com» must be one account and never two. This revision:
· STOPS, listing them, when two accounts have the same e-mail but for the case or the blanks
  around it. It merges nothing: whoever runs the upgrade decides which account stays (rename or
  delete the other), then runs the upgrade again;
· otherwise puts every e-mail in lower case, without the blanks around it;
· makes the uniqueness hold for lower(email) (`uq_users_email_lower`), the old index on the
  exact text staying as it is.

Compatible with the code of the previous version (expand): it writes the e-mail as it comes, and
a mixed-case twin of an existing account is now refused by the index, which that code already
answers with «This email is already registered».

Revision 0058, after 0057 — 2026-12-16. Approved by the owner. Forward only, as the others:
see docs/database-migrations.md.
"""
from alembic import op
import sqlalchemy as sa


revision = '0058'
down_revision = '0057'
branch_labels = None
depends_on = None


def upgrade() -> None:
    bind = op.get_bind()
    twins = bind.execute(sa.text(
        "SELECT lower(trim(email)) AS identity, array_agg(id ORDER BY id) AS ids, array_agg(email ORDER BY id) AS emails "
        "FROM users GROUP BY lower(trim(email)) HAVING count(*) > 1 ORDER BY lower(trim(email))"
    )).all()
    if twins:
        lines = [
            f"  {identity}: " + ", ".join(f"id {i} «{e}»" for i, e in zip(ids, emails))
            for identity, ids, emails in twins
        ]
        raise RuntimeError(
            "Cannot make the e-mails of the users unique without regard to case: these accounts have the same "
            "e-mail but for upper case or blanks. Nothing was merged or changed; rename or delete the ones "
            "that should not stay (the person's other account), then upgrade again:\n" + "\n".join(lines)
        )
    op.execute("UPDATE users SET email = lower(trim(email)) WHERE email <> lower(trim(email))")
    op.create_index('uq_users_email_lower', 'users', [sa.text('lower(email)')], unique=True)


def downgrade() -> None:
    # The new index goes; the e-mails stay in lower case, because the upper case they had is not
    # kept anywhere and cannot be given back.
    op.drop_index('uq_users_email_lower', table_name='users')
