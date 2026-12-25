package groups

import "testing"

func TestContactPhoneFromJID(t *testing.T) {
 tests := []struct {
  name string
  jid string
  want string
  ok bool
 }{
  {name: "valid phone JID", jid: "919876543210@c.us", want: "+919876543210", ok: true},
  {name: "minimum length", jid: "12345678@c.us", want: "+12345678", ok: true},
  {name: "maximum length", jid: "123456789012345@c.us", want: "+123456789012345", ok: true},
  {name: "too short", jid: "1234567@c.us", ok: false},
  {name: "too long", jid: "1234567890123456@c.us", ok: false},
  {name: "non numeric", jid: "91987abc3210@c.us", ok: false},
  {name: "LID JID", jid: "123456789012345@lid", ok: false},
  {name: "group JID", jid: "123456789-123456@g.us", ok: false},
  {name: "missing suffix", jid: "919876543210", ok: false},
 }
 for _, tt := range tests {
  t.Run(tt.name, func(t *testing.T) {
   got, ok := contactPhoneFromJID(tt.jid)
   if got != tt.want || ok != tt.ok {
    t.Fatalf("contactPhoneFromJID(%q) = (%q, %v), want (%q, %v)", tt.jid, got, ok, tt.want, tt.ok)
   }
  })
 }
}
