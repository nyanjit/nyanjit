package ir

// MathPi4Symbol names the binary expansion of 4/π read by inline
// trigonometric range reduction. The compiler provides its process-local
// address when the caller has not supplied a binding, except in a
// compile.ContextExternal function, which carries the table in its own code.
// Such a function's template refuses a link-time binding for the symbol
// (ErrInvalidFunction, as for any symbol the code does not reference); a
// compile-time binding in compile.Func.Constants is still used.
const MathPi4Symbol = "__nyanjit_math_pi4"
