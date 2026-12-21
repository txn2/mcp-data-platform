# internal/connredacted/

**`internal/connredacted/`**: How a connection's secret fields are read and saved back: a read shows each as "[REDACTED]", beside what is derived from its public parts (a certificate's expiry, a Google key's account), and a save that sends the placeholder has the stored value put back, so loading a form and saving it never overwrites a secret with the placeholder
