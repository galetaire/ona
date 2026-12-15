package main

// What showing your secret key answered: Windows Hello's
// UserConsentVerificationResult, which the other systems answer too
const (
	helloVerified = iota
	helloDeviceNotPresent
	helloNotConfigured
	helloDisabledByPolicy
	helloDeviceBusy
	helloRetriesExhausted
	helloCanceled
)
