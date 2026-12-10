package fsperm

// PrivateDirSDDL is a protected DACL granting full control, inherited by
// files and subdirectories, only to SYSTEM, Administrators and the owner.
// The hub uses it for its data directory (master.key, ovp.db).
const PrivateDirSDDL = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;OW)"
